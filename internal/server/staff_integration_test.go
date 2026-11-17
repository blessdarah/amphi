//go:build integration

package server

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"unisys/internal/foundation/staff"
	"unisys/internal/platform/ids"
)

// fakeIdP stands in for Keycloak: it records calls and can be told to refuse.
type fakeIdP struct {
	mu       sync.Mutex
	logins   map[string]staff.Login // subject → login
	enabled  map[string]bool
	invites  map[string]int
	deleted  []string
	failNext error // returned by the next CreateLogin
}

func newFakeIdP() *fakeIdP {
	return &fakeIdP{logins: map[string]staff.Login{}, enabled: map[string]bool{}, invites: map[string]int{}}
}

func (f *fakeIdP) CreateLogin(_ context.Context, _ string, l staff.Login) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failNext; err != nil {
		f.failNext = nil
		return "", err
	}
	for _, existing := range f.logins {
		if strings.EqualFold(existing.Email, l.Email) {
			return "", staff.ErrLoginExists
		}
	}
	sub := ids.New().String()
	f.logins[sub], f.enabled[sub] = l, true
	return sub, nil
}

func (f *fakeIdP) SendInvite(_ context.Context, _, sub string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invites[sub]++
	return nil
}

func (f *fakeIdP) UpdateLogin(_ context.Context, _, sub string, l staff.Login) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins[sub] = l
	return nil
}

func (f *fakeIdP) SetEnabled(_ context.Context, _, sub string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enabled[sub] = on
	return nil
}

func (f *fakeIdP) DeleteLogin(_ context.Context, _, sub string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, sub)
	delete(f.logins, sub)
	return nil
}

// withFakeIdP rebuilds the staff service and router of a test app around a fake provider.
func withFakeIdP(t *testing.T, a *App) *fakeIdP {
	t.Helper()
	idp := newFakeIdP()
	a.inf.identityProvider = idp
	a.staff = staff.NewService(staff.Deps{Tx: a.inf.db, Store: staff.NewStore(), Identity: idp, Roles: staffRoles{a},
		Access: a.inf.access, Clock: a.inf.clock})
	a.handler = newRouter(a.cfg, a.inf, a)
	return idp
}

func TestStaffAccounts(t *testing.T) {
	a := integrationApp(t)
	idp := withFakeIdP(t, a)
	sysadmin, registrar := as(t, a, "uba", "sysadmin"), as(t, a, "uba", "registrar")
	tag := strings.ToLower(letters(6))
	invite := map[string]any{"givenNames": "Ada", "familyName": "Nkem" + tag, "email": "ada." + tag + "@uba.cm",
		"staffNumber": "T/" + strings.ToUpper(tag), "contract": "part_time", "locale": "fr"}

	// invite: system administrator only
	if st, b := registrar.do("POST", "/v1/staff", invite); st != 403 {
		t.Fatalf("registrar invites: %d %v", st, b)
	}
	idp.failNext = errors.New("connection refused")
	if st, b := sysadmin.do("POST", "/v1/staff", invite); st != 502 || b["code"] != "staff.identity_provider_unavailable" {
		t.Fatalf("provider down: %d %v", st, b)
	}
	if st, b := sysadmin.do("GET", "/v1/staff?q="+tag, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("nothing should be saved when the provider is down: %d %v", st, b)
	}
	st, m := sysadmin.do("POST", "/v1/staff", invite)
	if st != 201 || m["status"] != "invited" || m["inviteSent"] != true || m["inviteExpired"] != false || m["contract"] != "part_time" {
		t.Fatalf("invite: %d %v", st, m)
	}
	userID := m["userId"].(string)
	var subject string
	for sub, l := range idp.logins {
		if l.Email == invite["email"] {
			subject = sub
		}
	}
	if subject == "" || idp.invites[subject] != 1 || idp.logins[subject].Locale != "fr" {
		t.Fatalf("login and invite at the provider: %v %v", idp.logins, idp.invites)
	}

	// uniqueness
	dupNumber := clone(invite)
	dupNumber["email"] = "other." + tag + "@uba.cm"
	if st, b := sysadmin.do("POST", "/v1/staff", dupNumber); st != 409 || b["code"] != "staff.staff_number_taken" {
		t.Fatalf("same staff number: %d %v", st, b)
	}
	dupEmail := clone(invite)
	dupEmail["staffNumber"] = "T2/" + strings.ToUpper(tag)
	dupEmail["email"] = strings.ToUpper(invite["email"].(string))
	if st, b := sysadmin.do("POST", "/v1/staff", dupEmail); st != 409 || b["code"] != "staff.email_taken" {
		t.Fatalf("same email, other case: %d %v", st, b)
	}

	// an invited person can be appointed straight away
	st, role := sysadmin.do("POST", "/v1/role-assignments", map[string]any{"userId": userID, "role": "department_secretary",
		"scopeId": seedID("uba", "dept:HIS").String()})
	if st != 201 {
		t.Fatalf("appoint an invited person: %d %v", st, role)
	}

	// first sign-in activates the account
	ada := caller{t: t, a: a, host: "uba.localhost", token: subject}
	if st, b := ada.do("GET", "/v1/roles", nil); st != 200 {
		t.Fatalf("first sign-in: %d %v", st, b)
	}
	if st, b := sysadmin.do("GET", "/v1/staff/"+userID, nil); st != 200 || b["status"] != "active" || b["activatedAt"] == nil {
		t.Fatalf("after first sign-in: %d %v", st, b)
	}
	_, cur := sysadmin.do("GET", "/v1/staff/"+userID, nil)
	v := cur["version"]

	// edit: the login follows an email change
	if st, b := sysadmin.do("PATCH", "/v1/staff/"+userID, map[string]any{"version": v, "email": "ada.n." + tag + "@uba.cm"}); st != 200 {
		t.Fatalf("edit email: %d %v", st, b)
	} else {
		v = b["version"]
	}
	if idp.logins[subject].Email != "ada.n."+tag+"@uba.cm" {
		t.Fatalf("provider email not updated: %v", idp.logins[subject])
	}
	if st, b := sysadmin.do("POST", "/v1/staff/"+userID+"/invite", map[string]any{"version": v}); st != 409 || b["code"] != "staff.wrong_status" {
		t.Fatalf("resend to an active account: %d %v", st, b)
	}

	// suspend: no sign-in, login disabled; reactivate: back
	st, b := sysadmin.do("POST", "/v1/staff/"+userID+"/suspend", map[string]any{"version": v, "reason": "Investigation"})
	if st != 200 || b["status"] != "suspended" || idp.enabled[subject] {
		t.Fatalf("suspend: %d %v enabled=%v", st, b, idp.enabled[subject])
	}
	if st, b := ada.do("GET", "/v1/roles", nil); st != 403 || b["code"] != "identity.account_disabled" {
		t.Fatalf("suspended sign-in: %d %v", st, b)
	}
	st, b = sysadmin.do("POST", "/v1/staff/"+userID+"/reactivate", map[string]any{"version": b2v(b, v)})
	if st != 200 || b["status"] != "active" || !idp.enabled[subject] {
		t.Fatalf("reactivate: %d %v", st, b)
	}
	v = b["version"]

	// deactivate: roles end the same day, sign-in refused
	st, d := sysadmin.do("POST", "/v1/staff/"+userID+"/deactivate", map[string]any{"version": v, "reason": "Contract ended"})
	if st != 200 || d["status"] != "deactivated" || d["rolesEnded"].(float64) != 1 || idp.enabled[subject] {
		t.Fatalf("deactivate: %d %v", st, d)
	}
	if st, b := sysadmin.do("GET", "/v1/role-assignments/"+role["id"].(string), nil); st != 200 || b["state"] != "revoked" {
		t.Fatalf("role after deactivation: %d %v", st, b)
	}
	if st, _ := ada.do("GET", "/v1/roles", nil); st != 403 {
		t.Fatalf("deactivated sign-in: %d", st)
	}
	if st, b := sysadmin.do("PATCH", "/v1/staff/"+userID, map[string]any{"version": d["version"], "givenNames": "Adaeze"}); st != 409 || b["code"] != "staff.deactivated" {
		t.Fatalf("edit deactivated: %d %v", st, b)
	}

	// guard rails: not yourself, not the last registrar
	me := seedID("uba", "user:sysadmin").String()
	_, self := sysadmin.do("GET", "/v1/staff/"+me, nil)
	if st, b := sysadmin.do("POST", "/v1/staff/"+me+"/deactivate", map[string]any{"version": self["version"]}); st != 403 || b["code"] != "staff.self" {
		t.Fatalf("deactivate yourself: %d %v", st, b)
	}
	reg := seedID("uba", "user:registrar").String()
	_, r := sysadmin.do("GET", "/v1/staff/"+reg, nil)
	if st, b := sysadmin.do("POST", "/v1/staff/"+reg+"/deactivate", map[string]any{"version": r["version"]}); st != 409 || b["code"] != "role.last_holder" {
		t.Fatalf("deactivate the last registrar: %d %v", st, b)
	}

	// list: seeded staff have records too; filters work
	if st, b := registrar.do("GET", "/v1/staff?status=deactivated&q="+tag, nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("list by status: %d %v", st, b)
	}
	if st, b := registrar.do("GET", "/v1/staff?limit=2", nil); st != 200 || len(b["items"].([]any)) != 2 || b["next"] == nil {
		t.Fatalf("list page: %d %v", st, b)
	} else if st, b2 := registrar.do("GET", "/v1/staff?limit=2&after="+b["next"].(string), nil); st != 200 || len(b2["items"].([]any)) == 0 {
		t.Fatalf("next page: %d %v", st, b2)
	}
}

// b2v returns the version from a response body, or the fallback.
func b2v(b map[string]any, fallback any) any {
	if v, ok := b["version"]; ok {
		return v
	}
	return fallback
}
