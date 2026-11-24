package adapter

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/access"
	"unisys/internal/database"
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

// HoldOverdue is hold.OverdueReader over fee's tables: the instalments fee counts as overdue
// today, for the nightly reconcile. A small read, not a fee import: hold reads nothing else of fee.
func HoldOverdue(c *calendar.Directory) hold.OverdueReader { return holdOverdue{c} }

type holdOverdue struct{ c *calendar.Directory }

// TODO(M17 fee merge): switch to the hold settings fee snapshots on each invoice (migration
// 00029_fees_second_slice.sql): the grace days after a due date, the ignore-below threshold, the
// blocks and the lift roles. Until then: overdue = due_on < today (no grace), any amount left
// (threshold 0), only instalments marked blocks_registration, blocks {registration}, lift roles
// {bursar}. With the fee columns, the query becomes
//
//	i.due_on + inv.<grace days> < $2 and <remaining overdue on the invoice> >= inv.<ignore below>
//	select … inv.<blocks>, inv.<lift roles>
//
// and drops the blocks_registration filter if fee's overdue job no longer uses it.
const overdueSQL = `
select i.invoice_id, inv.student_id, i.seq, i.due_on,
       i.amount - coalesce((select sum(a.amount) from invoice_allocations a
                            where a.tenant_id = i.tenant_id and a.invoice_id = i.invoice_id and a.seq = i.seq), 0) as remaining
from invoice_instalments i
join invoices inv on inv.tenant_id = i.tenant_id and inv.id = i.invoice_id
where i.tenant_id = $1 and i.blocks_registration and i.due_on < $2::date
  and inv.status in ('issued', 'partially_paid')`

func (a holdOverdue) Overdue(ctx context.Context) ([]hold.OverdueInstalment, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := database.Conn(ctx).Query(ctx, `select * from (`+overdueSQL+`) o where remaining > 0 order by student_id, invoice_id, seq`,
		tid, a.c.Today(ctx))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (hold.OverdueInstalment, error) {
		var o hold.OverdueInstalment
		var seq int32
		err := r.Scan(&o.InvoiceID, &o.StudentID, &seq, &o.DueOn, &o.Remaining)
		o.Seq = int(seq)
		o.Blocks, o.LiftRoles = []string{string(hold.BlockRegistration)}, []string{string(access.RoleBursar)}
		return o, err
	})
}
