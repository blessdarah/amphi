package adapter

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/student"
)

// HoldStudents adapts student.Directory → hold.Students.
func HoldStudents(d *student.Directory) hold.Students { return holdStudents{d} }

type holdStudents struct{ d *student.Directory }

func (a holdStudents) CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	return a.d.CurrentFor(ctx, personID)
}

func (a holdStudents) Search(ctx context.Context, q string, limit int) ([]hold.StudentRow, error) {
	rows, err := a.d.Search(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	out := make([]hold.StudentRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, hold.StudentRow{ID: r.ID, ProgrammeID: r.ProgrammeID, Matricule: r.Matricule,
			Name: strings.TrimSpace(r.GivenNames + " " + r.FamilyName), Level: r.Level})
	}
	return out, nil
}

func (a holdStudents) Rows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]hold.StudentRow, error) {
	rows, err := a.d.Rows(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]hold.StudentRow, len(rows))
	for _, r := range rows {
		out[r.ID] = hold.StudentRow{ID: r.ID, ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Matricule: r.Matricule,
			Name: r.Name, Level: r.Level}
	}
	return out, nil
}

// HoldStaff adapts staff.Directory → hold.Staff (names by user).
func HoldStaff(d *staff.Directory) hold.Staff { return holdStaff{d} }

type holdStaff struct{ d *staff.Directory }

func (a holdStaff) Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, u := range users {
		m, err := a.d.ForUser(ctx, u)
		if err != nil {
			return nil, err
		}
		if m != nil {
			out[u] = strings.TrimSpace(m.GivenNames + " " + m.FamilyName)
		}
	}
	return out, nil
}

// HoldCalendar adapts calendar.Directory → hold.Calendar.
func HoldCalendar(d *calendar.Directory) hold.Calendar { return holdCalendar{d} }

type holdCalendar struct{ d *calendar.Directory }

func (a holdCalendar) Today(ctx context.Context) time.Time { return a.d.Today(ctx) }

// HoldRoles adapts access.CallerRoles → hold.Roles.
func HoldRoles() hold.Roles { return holdRoles{} }

type holdRoles struct{}

func (holdRoles) Caller(ctx context.Context) ([]string, bool, error) { return access.CallerRoles(ctx) }

// HoldOverdue adapts fee's Directory → hold.OverdueReader: the instalments fee's own rule
// (due date plus grace days, ignore-below threshold, the invoice's hold settings) says block today,
// so the reconcile and the daily InstalmentOverdue job can't disagree.
func HoldOverdue(f func() *fee.Directory) hold.OverdueReader { return holdOverdue{f} }

type holdOverdue struct{ f func() *fee.Directory }

func (a holdOverdue) Overdue(ctx context.Context) ([]hold.OverdueInstalment, error) {
	items, err := a.f().OverdueBlocking(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]hold.OverdueInstalment, 0, len(items))
	for _, o := range items {
		out = append(out, hold.OverdueInstalment{InvoiceID: o.InvoiceID, StudentID: o.StudentID, Seq: o.Seq, DueOn: o.DueOn,
			Remaining: int64(o.Remaining), Blocks: o.Blocks, LiftRoles: o.LiftRoles})
	}
	return out, nil
}
