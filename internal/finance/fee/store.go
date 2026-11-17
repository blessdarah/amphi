package fee

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/finance/fee/db"
	"unisys/internal/platform/money"
)

// PGStore loads the Invoice aggregate through the sqlc code in ./db.
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) CurrentForStudent(ctx context.Context, studentID, yearID uuid.UUID) (*Invoice, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	r, err := q.GetInvoiceForYear(ctx, db.GetInvoiceForYearParams{TenantID: tid, StudentID: studentID, AcademicYearID: yearID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoInvoice
	}
	if err != nil {
		return nil, err
	}
	inv := &Invoice{ID: r.ID, StudentID: r.StudentID, YearID: r.AcademicYearID, StructureID: r.StructureID,
		Status: InvoiceStatus(r.Status), Version: int(r.Version)}

	lines, err := q.ListInvoiceLines(ctx, db.ListInvoiceLinesParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		inv.Lines = append(inv.Lines, Line{Item: l.ItemCode, Amount: money.XAF(l.Amount)})
	}
	ins, err := q.ListInvoiceInstalments(ctx, db.ListInvoiceInstalmentsParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return nil, err
	}
	for _, in := range ins {
		inv.Instalments = append(inv.Instalments, Instalment{Seq: int(in.Seq), Amount: money.XAF(in.Amount),
			DueOn: in.DueOn, BlocksRegistration: in.BlocksRegistration})
	}
	allocs, err := q.ListInvoiceAllocations(ctx, db.ListInvoiceAllocationsParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return nil, err
	}
	for _, a := range allocs {
		inv.Allocations = append(inv.Allocations, Allocation{PaymentID: a.PaymentID, Seq: int(a.Seq),
			Amount: money.XAF(a.Amount), At: a.AllocatedAt})
	}
	ws, err := q.ListApprovedWaivers(ctx, db.ListApprovedWaiversParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return nil, err
	}
	for _, w := range ws {
		inv.Waivers = append(inv.Waivers, AppliedWaiver{ID: w.ID, Sponsor: w.Sponsor, Amount: money.XAF(w.Amount)})
	}
	return inv, nil
}
