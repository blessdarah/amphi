package registration

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Exception is a student's request the window board routes to the right person (A-17): a late
// registration to the Registrar, a credit maximum above the programme's to the HOD.
type Exception struct {
	ID           uuid.UUID
	StudentID    uuid.UUID
	SemesterID   uuid.UUID
	DepartmentID uuid.UUID
	Kind         ExceptionKind
	Status       ExceptionStatus
	Reason       string
	Credits      *int       // over_credit: the maximum asked for
	UntilOn      *time.Time // late: the last day the student may register, set on approval
	RequestedBy  uuid.UUID
	RequestedAt  time.Time
	DecidedBy    *uuid.UUID
	DecidedAt    *time.Time
	DecisionNote string
	Version      int
}

type ExceptionKind string

const (
	ExceptionLate       ExceptionKind = "late"
	ExceptionOverCredit ExceptionKind = "over_credit"
)

type ExceptionStatus string

const (
	ExceptionPending  ExceptionStatus = "pending"
	ExceptionApproved ExceptionStatus = "approved"
	ExceptionRefused  ExceptionStatus = "refused"
)

// NewException is a student's request. The reason is what the decider reads.
func NewException(id, student, semester, department uuid.UUID, kind ExceptionKind, reason string, credits *int,
	by uuid.UUID, now time.Time) (Exception, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) < 5 || len(reason) > 1000 {
		return Exception{}, invalid("reason", "5 to 1000 characters")
	}
	if kind == ExceptionOverCredit && (credits == nil || *credits < 1 || *credits > 60) {
		return Exception{}, invalid("credits", "1 to 60")
	}
	if kind == ExceptionLate {
		credits = nil
	}
	return Exception{ID: id, StudentID: student, SemesterID: semester, DepartmentID: department, Kind: kind,
		Status: ExceptionPending, Reason: reason, Credits: credits, RequestedBy: by, RequestedAt: now, Version: 1}, nil
}

// Decide approves or refuses. A late registration needs the last day, from today on; a refusal
// needs a note the student will read.
func (e *Exception) Decide(approve bool, note string, until *time.Time, today time.Time, by uuid.UUID, now time.Time) error {
	if e.Status != ExceptionPending {
		return ErrExceptionDecided
	}
	note = strings.TrimSpace(note)
	if len(note) > 1000 {
		return invalid("note", "at most 1000 characters")
	}
	if approve {
		if e.Kind == ExceptionLate {
			if until == nil || until.Before(today) {
				return invalid("untilOn", "a date from today")
			}
			e.UntilOn = until
		}
		e.Status = ExceptionApproved
	} else {
		if note == "" {
			return invalid("note", "required when refusing")
		}
		e.Status = ExceptionRefused
	}
	e.DecisionNote, e.DecidedBy, e.DecidedAt = note, &by, &now
	return nil
}
