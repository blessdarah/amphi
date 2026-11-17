package staff

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)

func sample() Details {
	return Details{GivenNames: " Grace ", FamilyName: "Mbuh", StaffNumber: "uba/2026/0142", Contract: ContractPermanent,
		Email: " Grace.Mbuh@UBA.cm ", Phone: "+237 677 12 34 56", Locale: "FR"}
}

func field(err error) any {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Params["field"]
	}
	return nil
}

func code(err error) apperr.Code {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestNewNormalisesAndStartsInvited(t *testing.T) {
	m, err := New(uuid.New(), uuid.New(), "kc-1", sample(), now)
	if err != nil {
		t.Fatal(err)
	}
	if m.GivenNames != "Grace" || m.StaffNumber != "UBA/2026/0142" || m.Email != "grace.mbuh@uba.cm" ||
		m.Phone != "+237677123456" || m.Locale != "fr" || m.Status != StatusInvited {
		t.Fatalf("got %+v", m)
	}
	if !m.InviteExpiresAt.Equal(now.Add(7*24*time.Hour)) || m.InviteExpired(now) || !m.InviteExpired(now.Add(8*24*time.Hour)) {
		t.Errorf("invite expiry: %v", m.InviteExpiresAt)
	}
}

func TestDetailsChecks(t *testing.T) {
	cases := map[string]func(d *Details){
		"givenNames":  func(d *Details) { d.GivenNames = " " },
		"staffNumber": func(d *Details) { d.StaffNumber = "a b" },
		"contract":    func(d *Details) { d.Contract = "intern" },
		"email":       func(d *Details) { d.Email = "grace at uba" },
		"phone":       func(d *Details) { d.Phone = "12" },
		"locale":      func(d *Details) { d.Locale = "de" },
	}
	for want, mutate := range cases {
		d := sample()
		mutate(&d)
		if _, err := d.Check(); field(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestLifecycle(t *testing.T) {
	admin := uuid.New()
	m, _ := New(uuid.New(), uuid.New(), "kc-1", sample(), now)
	if err := m.Suspend(admin); code(err) != "staff.wrong_status" {
		t.Errorf("suspend an invited account: %v", err)
	}
	if err := m.ResendInvite(now.Add(24 * time.Hour)); err != nil || !m.InviteExpiresAt.Equal(now.Add(8*24*time.Hour)) || m.Version != 2 {
		t.Fatalf("resend: %v %+v", err, m)
	}
	m.Status = StatusActive // first sign-in (done by identity.Users.Activate)
	if err := m.ResendInvite(now); code(err) != "staff.wrong_status" {
		t.Errorf("resend to an active account: %v", err)
	}
	if err := m.Suspend(m.UserID); err != ErrSelf {
		t.Errorf("suspend yourself: %v", err)
	}
	if err := m.Suspend(admin); err != nil || m.Status != StatusSuspended {
		t.Fatalf("suspend: %v", err)
	}
	if err := m.Reactivate(admin, now); err != nil || m.Status != StatusActive {
		t.Fatalf("reactivate: %v", err)
	}
	if err := m.Deactivate(admin, now); err != nil || m.Status != StatusDeactivated || m.DeactivatedAt == nil {
		t.Fatalf("deactivate: %v", err)
	}
	name := "Grace Ann"
	if err := m.Edit(Changes{GivenNames: &name}); err != ErrDeactivatedLocked {
		t.Errorf("edit deactivated: %v", err)
	}
	if err := m.Deactivate(admin, now); code(err) != "staff.wrong_status" {
		t.Errorf("deactivate twice: %v", err)
	}
	if err := m.Reactivate(admin, now); err != nil || m.Status != StatusActive || m.DeactivatedAt != nil {
		t.Fatalf("re-hire: %v %+v", err, m)
	}
}

func TestEditAndLoginChanged(t *testing.T) {
	m, _ := New(uuid.New(), uuid.New(), "kc-1", sample(), now)
	before := m
	phone := ""
	if err := m.Edit(Changes{Phone: &phone}); err != nil || m.Phone != "" || m.LoginChanged(before) {
		t.Fatalf("phone edit: %v %+v", err, m)
	}
	email := "g.mbuh@uba.cm"
	before = m
	if err := m.Edit(Changes{Email: &email}); err != nil || !m.LoginChanged(before) || m.Version != 3 {
		t.Fatalf("email edit: %v", err)
	}
	bad := "nope"
	if err := m.Edit(Changes{Email: &bad}); field(err) != "email" || m.Email != email {
		t.Errorf("bad edit should leave the member untouched: %v %+v", err, m)
	}
}
