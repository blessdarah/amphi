//go:build integration

package finance

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/platform/actor"
	"unisys/internal/tenancy"
)

// S-06 against the seeded database (make migrate-up seed), through the real router and
// middleware chain. Only token verification is faked: the subject in the "token" is used as-is.

// subject looks up the seeded user of the student with this matricule.
func subject(t *testing.T, a *App, slug, matricule string) (sub string, studentID uuid.UUID) {
	t.Helper()
	ctx := tenancy.With(context.Background(), tenantBySlug(t, a, slug))
	err := a.DB().ReadTx(ctx, func(ctx context.Context) error {
		return connQueryRow(ctx, `select u.oidc_subject, s.id from users u join students s on s.person_id = u.person_id
			where s.matricule = $1`, matricule).Scan(&sub, &studentID)
	})
	if err != nil {
		t.Fatalf("subject for %s/%s: %v", slug, matricule, err)
	}
	return sub, studentID
}

func getFees(t *testing.T, a *App, host, token string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", "/v1/me/fees", nil)
	req.Host = host
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestS06MyFees(t *testing.T) {
	a := integrationApp(t)
	sub40, _ := subject(t, a, "uba", "24SC0040")
	sub01, _ := subject(t, a, "uba", "24SC0001")

	code, body := getFees(t, a, "uba.localhost", sub40)
	if code != 200 {
		t.Fatalf("student40: %d %v", code, body)
	}
	sum := body["summary"].(map[string]any)
	if sum["total"].(float64) != 350000 || sum["paid"].(float64) != 50000 || sum["balance"].(float64) != 300000 {
		t.Errorf("summary %v", sum)
	}
	holds := body["holds"].([]any)
	if len(holds) != 1 {
		t.Fatalf("holds %v", holds)
	}
	clear := holds[0].(map[string]any)["gate"].(map[string]any)["clear"].(map[string]any)
	if clear["type"] != "pay_instalment" || clear["params"].(map[string]any)["amount"].(float64) != 100000 {
		t.Errorf("clear action %v", clear)
	}

	if code, body := getFees(t, a, "uba.localhost", sub01); code != 200 || len(body["holds"].([]any)) != 0 {
		t.Errorf("student01: %d %v", code, body)
	}
	// A uba subject has no account at inst: RLS hides the users row.
	if code, body := getFees(t, a, "inst.localhost", sub40); code != 403 || body["code"] != "identity.no_account" {
		t.Errorf("cross-tenant subject: %d %v", code, body["code"])
	}
	if code, _ := getFees(t, a, "uba.localhost", ""); code != 401 {
		t.Errorf("no token: %d", code)
	}
}

func TestS06Gates(t *testing.T) {
	a := integrationApp(t)
	ctx := tenancy.With(context.Background(), tenantBySlug(t, a, "uba"))
	ctx = actor.With(ctx, actor.System(actor.KindSystem))

	cases := map[string][]string{
		"24SC0001": nil,                                                             // enrolled, paid
		"24SC0040": {string(gate.HoldRegistration)},                                 // part-paid → hold
		"24SC0049": {string(gate.StatusNotEnrolled), string(gate.HoldRegistration)}, // not enrolled this year + unpaid
	}
	for matricule, want := range cases {
		_, sid := subject(t, a, "uba", matricule)
		var res gate.Result
		err := a.DB().ReadTx(ctx, func(ctx context.Context) error {
			var err error
			res, err = a.Services().Gates.Check(ctx, sid, gate.RegistrationSubmit)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		// window.closed depends on today's date against the seeded calendar: when it shows, it
		// comes first (ADR-008), and the rest is what this test is about.
		var got []string
		for i, g := range res.Blocked {
			if g.Code == string(gate.WindowClosed) {
				if i != 0 {
					t.Errorf("%s: window.closed at %d, want first", matricule, i)
				}
				continue
			}
			got = append(got, g.Code)
		}
		if len(got) != len(want) {
			t.Errorf("%s: blocked %v want %v", matricule, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: blocked %v want %v", matricule, got, want)
			}
		}
	}
}
