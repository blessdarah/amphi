package roles

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
)

func TestNewAppointment(t *testing.T) {
	unit, user, registrar := uuid.New(), uuid.New(), uuid.New()
	a, err := NewAppointment(uuid.New(), unit, user, registrar, "hod", at(24*time.Hour), at(3*365*24*time.Hour), " Senate 2026/41 ", now)
	if err != nil || a.Status != AppointmentPending || a.Reason != "Senate 2026/41" || !a.ValidFrom.Equal(*at(24 * time.Hour)) {
		t.Fatalf("new: %v %+v", err, a)
	}
	if _, err := NewAppointment(uuid.New(), unit, user, registrar, "bursar", nil, nil, "", now); err != ErrNotHeadRole {
		t.Errorf("not a head post: %v", err)
	}
	if _, err := NewAppointment(uuid.New(), unit, registrar, registrar, "dean", nil, nil, "", now); err != ErrSelf {
		t.Errorf("proposing yourself: %v", err)
	}
	if _, err := NewAppointment(uuid.New(), unit, user, registrar, "hod", at(-48*time.Hour), nil, "", now); field(err) != "validFrom" {
		t.Errorf("in the past: %v", err)
	}
	if _, err := NewAppointment(uuid.New(), unit, user, registrar, "hod", at(time.Hour), at(time.Minute), "", now); field(err) != "validTo" {
		t.Errorf("ends before it starts: %v", err)
	}
}

// BR-ACCESS-008: whoever proposed it, or is appointed by it, doesn't decide it.
func TestConfirmAndDecline(t *testing.T) {
	user, registrar, dean := uuid.New(), uuid.New(), uuid.New()
	a, _ := NewAppointment(uuid.New(), uuid.New(), user, registrar, "hod", nil, nil, "", now)
	if err := a.Confirm(registrar, uuid.New(), now); err != ErrOwnAppointment {
		t.Errorf("proposer confirms: %v", err)
	}
	if err := a.Confirm(user, uuid.New(), now); err != ErrSelf {
		t.Errorf("appointee confirms: %v", err)
	}
	if err := a.Decline(dean, " ", now); field(err) != "reason" {
		t.Errorf("decline without a reason: %v", err)
	}
	later := now.Add(72 * time.Hour) // confirmed three days after a term that started "now"
	assignment := uuid.New()
	if err := a.Confirm(dean, assignment, later); err != nil || a.Status != AppointmentConfirmed ||
		*a.AssignmentID != assignment || !a.ValidFrom.Equal(later) || a.Version != 2 {
		t.Fatalf("confirm: %v %+v", err, a)
	}
	if err := a.Decline(dean, "no", later); err != ErrAppointmentDecided {
		t.Errorf("decided twice: %v", err)
	}
	if err := a.Withdraw(registrar, later); err != ErrAppointmentDecided {
		t.Errorf("withdraw a decided one: %v", err)
	}

	b, _ := NewAppointment(uuid.New(), uuid.New(), user, registrar, "dean", nil, at(24*time.Hour), "", now)
	if err := b.Confirm(dean, uuid.New(), now.Add(48*time.Hour)); field(err) != "validTo" || b.Status != AppointmentPending || !b.ValidFrom.Equal(now) {
		t.Errorf("term ended while it waited: %v", err)
	}
	if err := b.Withdraw(registrar, now); err != nil || b.Status != AppointmentWithdrawn {
		t.Errorf("withdraw: %v", err)
	}
}

func TestConfirmAction(t *testing.T) {
	if confirmAction("dean") != access.HeadConfirmDean || confirmAction("hod") != access.HeadConfirmHOD {
		t.Error("the Vice-Chancellor confirms a Dean, the Dean a head of department")
	}
}
