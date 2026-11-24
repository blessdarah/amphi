package admission

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ListStatus is an admission list's state. A faculty with no row yet is a draft: its decisions
// still change.
type ListStatus string

const (
	ListDraft    ListStatus = "draft" // never stored
	ListPending  ListStatus = "pending"
	ListReturned ListStatus = "returned"
	ListApproved ListStatus = "approved"
)

// Frozen: the faculty's decisions can't change (sent to the Dean, or approved).
func (s ListStatus) Frozen() bool { return s == ListPending || s == ListApproved }

// AdmissionList is a faculty's list for an intake (ADM-FS-2627 v1): sent by an admissions
// officer, approved or returned by the Dean of the faculty, never by whoever sent it.
type AdmissionList struct {
	ID            uuid.UUID
	IntakeID      uuid.UUID
	FacultyID     uuid.UUID
	Round         int // v1, v2 … each send after a return
	Status        ListStatus
	SentBy        uuid.UUID
	SentAt        time.Time
	DecidedBy     *uuid.UUID
	DecidedAt     *time.Time
	Comment       string
	LettersSentAt *time.Time
	Version       int
}

// NewList is a faculty's list on its first send.
func NewList(id, intake, faculty, by uuid.UUID, now time.Time) AdmissionList {
	return AdmissionList{ID: id, IntakeID: intake, FacultyID: faculty, Round: 1, Status: ListPending, SentBy: by, SentAt: now, Version: 1}
}

// Resend sends a returned list again as the next round.
func (l *AdmissionList) Resend(by uuid.UUID, now time.Time) error {
	if l.Status != ListReturned {
		return wrongStatus(l.Status, ListReturned)
	}
	l.Round, l.Status, l.SentBy, l.SentAt, l.DecidedBy, l.DecidedAt, l.Comment = l.Round+1, ListPending, by, now, nil, nil, ""
	l.Version++
	return nil
}

func (l *AdmissionList) decide(to ListStatus, by uuid.UUID, comment string, now time.Time) error {
	if l.Status != ListPending {
		return wrongStatus(l.Status, ListPending)
	}
	if by == l.SentBy {
		return ErrOwnList
	}
	comment = strings.TrimSpace(comment)
	if len(comment) > 1000 {
		return invalid("comment", "at most 1000 characters")
	}
	l.Status, l.DecidedBy, l.DecidedAt, l.Comment = to, &by, &now, comment
	l.Version++
	return nil
}

// Approve: the Dean approves the faculty's list.
func (l *AdmissionList) Approve(by uuid.UUID, comment string, now time.Time) error {
	return l.decide(ListApproved, by, comment, now)
}

// Return: the Dean sends it back with a comment; the faculty's decisions reopen.
func (l *AdmissionList) Return(by uuid.UUID, comment string, now time.Time) error {
	if strings.TrimSpace(comment) == "" {
		return ErrCommentRequired
	}
	return l.decide(ListReturned, by, comment, now)
}

// LettersSent marks the letters of an approved list as sent.
func (l *AdmissionList) LettersSent(now time.Time) error {
	if l.Status != ListApproved {
		return wrongStatus(l.Status, ListApproved)
	}
	if l.LettersSentAt != nil {
		return ErrLettersSent
	}
	l.LettersSentAt = &now
	l.Version++
	return nil
}

// Label is ADM-<faculty code>-<intake code> v<round>, e.g. ADM-FS-INT-2627-MAIN v1.
func (l AdmissionList) Label(facultyCode, intakeCode string) string {
	return "ADM-" + facultyCode + "-" + intakeCode + " v" + strconv.Itoa(l.Round)
}
