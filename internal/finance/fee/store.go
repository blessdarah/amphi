package fee

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/finance/fee/db"
	"unisys/internal/platform/apperr"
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
	return inv, loadInvoice(ctx, q, tid, inv)
}

// InvoiceForUpdate loads an invoice and locks it, so allocations to it run one at a time.
func (PGStore) InvoiceForUpdate(ctx context.Context, id uuid.UUID) (*Invoice, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	r, err := q.GetInvoiceForUpdate(ctx, db.GetInvoiceForUpdateParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoInvoice
	}
	if err != nil {
		return nil, err
	}
	inv := &Invoice{ID: r.ID, StudentID: r.StudentID, YearID: r.AcademicYearID, StructureID: r.StructureID,
		Status: InvoiceStatus(r.Status), Version: int(r.Version)}
	return inv, loadInvoice(ctx, q, tid, inv)
}

// SaveAllocations appends the new allocations and writes the invoice's status and version.
func (PGStore) SaveAllocations(ctx context.Context, inv *Invoice, added []Allocation) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	for _, a := range added {
		if err := q.InsertAllocation(ctx, db.InsertAllocationParams{TenantID: tid, InvoiceID: inv.ID, PaymentID: a.PaymentID,
			Seq: int32(a.Seq), Amount: int64(a.Amount), AllocatedAt: a.At}); err != nil {
			return err
		}
	}
	n, err := q.UpdateInvoiceStatus(ctx, db.UpdateInvoiceStatusParams{TenantID: tid, ID: inv.ID, Status: string(inv.Status), Version: int32(inv.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.Conflict(apperr.CodeConflict)
	}
	return nil
}

func loadInvoice(ctx context.Context, q *db.Queries, tid uuid.UUID, inv *Invoice) error {
	lines, err := q.ListInvoiceLines(ctx, db.ListInvoiceLinesParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return err
	}
	for _, l := range lines {
		inv.Lines = append(inv.Lines, Line{Item: l.ItemCode, Amount: money.XAF(l.Amount)})
	}
	ins, err := q.ListInvoiceInstalments(ctx, db.ListInvoiceInstalmentsParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return err
	}
	for _, in := range ins {
		inv.Instalments = append(inv.Instalments, Instalment{Seq: int(in.Seq), Amount: money.XAF(in.Amount),
			DueOn: in.DueOn, BlocksRegistration: in.BlocksRegistration})
	}
	allocs, err := q.ListInvoiceAllocations(ctx, db.ListInvoiceAllocationsParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return err
	}
	for _, a := range allocs {
		inv.Allocations = append(inv.Allocations, Allocation{PaymentID: a.PaymentID, Seq: int(a.Seq),
			Amount: money.XAF(a.Amount), At: a.AllocatedAt})
	}
	ws, err := q.ListApprovedWaivers(ctx, db.ListApprovedWaiversParams{TenantID: tid, InvoiceID: inv.ID})
	if err != nil {
		return err
	}
	for _, w := range ws {
		inv.Waivers = append(inv.Waivers, AppliedWaiver{ID: w.ID, Sponsor: w.Sponsor, Amount: money.XAF(w.Amount)})
	}
	return nil
}

// ---------- fee structures (A-09) ----------

func (PGStore) InsertStructure(ctx context.Context, s Structure) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertStructure(ctx, db.InsertStructureParams{ID: s.ID, TenantID: tid,
		AcademicYearID: s.YearID, ProgrammeID: s.ProgrammeID, Level: int32(s.Level), Category: s.Category,
		Version: int32(s.Number), Status: string(s.Status), RowVersion: int32(s.Version), CreatedAt: s.CreatedAt})
	if database.IsUniqueViolation(err) { // a draft already exists, or two requests raced for the number
		return ErrStructureExists
	}
	if err != nil {
		return err
	}
	return writeStructureContents(ctx, tid, s, false)
}

func writeStructureContents(ctx context.Context, tid uuid.UUID, s Structure, replace bool) error {
	q := db.New(database.Conn(ctx))
	if replace {
		if err := q.DeleteStructureItems(ctx, db.DeleteStructureItemsParams{TenantID: tid, StructureID: s.ID}); err != nil {
			return err
		}
		if err := q.DeleteStructureInstalments(ctx, db.DeleteStructureInstalmentsParams{TenantID: tid, StructureID: s.ID}); err != nil {
			return err
		}
	}
	for _, it := range s.Items {
		if err := q.InsertStructureItem(ctx, db.InsertStructureItemParams{TenantID: tid, StructureID: s.ID,
			ItemCode: it.Code, Amount: int64(it.Amount)}); err != nil {
			return err
		}
	}
	for _, in := range s.Instalments {
		if err := q.InsertStructureInstalment(ctx, db.InsertStructureInstalmentParams{TenantID: tid, StructureID: s.ID,
			Seq: int32(in.Seq), BasisPoints: int32(in.BasisPoints), DueOn: in.DueOn,
			BlocksRegistration: in.BlocksRegistration}); err != nil {
			return err
		}
	}
	return nil
}

func structureFrom(id, year, programme uuid.UUID, level int32, category string, number int32, status string,
	publishedAt *time.Time, publishedBy *uuid.UUID, rowVersion int32, created, updated time.Time) Structure {
	return Structure{ID: id, YearID: year, ProgrammeID: programme, Level: int(level), Category: category,
		Number: int(number), Status: StructureStatus(status), PublishedAt: publishedAt, PublishedBy: publishedBy,
		Version: int(rowVersion), CreatedAt: created, UpdatedAt: updated}
}

// loadContents fills in the items and instalments of the given structures.
func loadContents(ctx context.Context, tid uuid.UUID, ss []Structure) error {
	if len(ss) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(ss))
	at := make(map[uuid.UUID]int, len(ss))
	for i := range ss {
		ids[i], at[ss[i].ID] = ss[i].ID, i
		ss[i].Items, ss[i].Instalments = []StructureItem{}, []StructureInstalment{}
	}
	q := db.New(database.Conn(ctx))
	items, err := q.ListStructureItems(ctx, db.ListStructureItemsParams{TenantID: tid, StructureIds: ids})
	if err != nil {
		return err
	}
	for _, r := range items {
		i := at[r.StructureID]
		ss[i].Items = append(ss[i].Items, StructureItem{Code: r.ItemCode, Amount: money.XAF(r.Amount)})
	}
	for i := range ss { // the matrix's order, as saved
		slices.SortFunc(ss[i].Items, func(a, b StructureItem) int {
			return slices.Index(ItemCodes, a.Code) - slices.Index(ItemCodes, b.Code)
		})
	}
	ins, err := q.ListStructureInstalments(ctx, db.ListStructureInstalmentsParams{TenantID: tid, StructureIds: ids})
	if err != nil {
		return err
	}
	for _, r := range ins {
		i := at[r.StructureID]
		ss[i].Instalments = append(ss[i].Instalments, StructureInstalment{Seq: int(r.Seq), BasisPoints: int(r.BasisPoints),
			DueOn: r.DueOn, BlocksRegistration: r.BlocksRegistration})
	}
	return nil
}

func (PGStore) GetStructure(ctx context.Context, id uuid.UUID, lock bool) (Structure, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Structure{}, err
	}
	q := db.New(database.Conn(ctx))
	var s Structure
	if lock {
		r, err := q.GetStructureForUpdate(ctx, db.GetStructureForUpdateParams{TenantID: tid, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return Structure{}, ErrStructureNotFound
		}
		if err != nil {
			return Structure{}, err
		}
		s = structureFrom(r.ID, r.AcademicYearID, r.ProgrammeID, r.Level, r.Category, r.Version, r.Status, r.PublishedAt, r.PublishedBy, r.RowVersion, r.CreatedAt, r.UpdatedAt)
	} else {
		r, err := q.GetStructure(ctx, db.GetStructureParams{TenantID: tid, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return Structure{}, ErrStructureNotFound
		}
		if err != nil {
			return Structure{}, err
		}
		s = structureFrom(r.ID, r.AcademicYearID, r.ProgrammeID, r.Level, r.Category, r.Version, r.Status, r.PublishedAt, r.PublishedBy, r.RowVersion, r.CreatedAt, r.UpdatedAt)
	}
	one := []Structure{s}
	if err := loadContents(ctx, tid, one); err != nil {
		return Structure{}, err
	}
	return one[0], nil
}

func (PGStore) ListStructures(ctx context.Context, f StructureFilter, limit int) ([]Structure, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListStructuresParams{TenantID: tid, AcademicYearID: f.YearID, ProgrammeID: f.ProgrammeID, Category: f.Category, RowLimit: int32(limit)}
	if f.Level != nil {
		l := int32(*f.Level)
		p.Level = &l
	}
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListStructures(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Structure, 0, len(rows))
	for _, r := range rows {
		out = append(out, structureFrom(r.ID, r.AcademicYearID, r.ProgrammeID, r.Level, r.Category, r.Version, r.Status, r.PublishedAt, r.PublishedBy, r.RowVersion, r.CreatedAt, r.UpdatedAt))
	}
	return out, loadContents(ctx, tid, out)
}

// PublishedStructure locks the structure in force for the same key, if there is one.
func (PGStore) PublishedStructure(ctx context.Context, s Structure) (*Structure, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := db.New(database.Conn(ctx)).PublishedStructureForUpdate(ctx, db.PublishedStructureForUpdateParams{
		TenantID: tid, AcademicYearID: s.YearID, ProgrammeID: s.ProgrammeID, Level: int32(s.Level), Category: s.Category})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	one := []Structure{structureFrom(r.ID, r.AcademicYearID, r.ProgrammeID, r.Level, r.Category, r.Version, r.Status, r.PublishedAt, r.PublishedBy, r.RowVersion, r.CreatedAt, r.UpdatedAt)}
	if err := loadContents(ctx, tid, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

func (PGStore) NextStructureNumber(ctx context.Context, s Structure) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).NextStructureNumber(ctx, db.NextStructureNumberParams{
		TenantID: tid, AcademicYearID: s.YearID, ProgrammeID: s.ProgrammeID, Level: int32(s.Level), Category: s.Category})
	return int(n), err
}

func (PGStore) UpdateStructure(ctx context.Context, s Structure, contents bool) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateStructure(ctx, db.UpdateStructureParams{TenantID: tid, ID: s.ID,
		Status: string(s.Status), PublishedAt: s.PublishedAt, PublishedBy: s.PublishedBy,
		RowVersion: int32(s.Version), UpdatedAt: s.UpdatedAt})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStructureStale
	}
	if contents {
		return writeStructureContents(ctx, tid, s, true)
	}
	return nil
}

func (PGStore) DeleteStructure(ctx context.Context, s Structure) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	if err := q.DeleteStructureItems(ctx, db.DeleteStructureItemsParams{TenantID: tid, StructureID: s.ID}); err != nil {
		return err
	}
	if err := q.DeleteStructureInstalments(ctx, db.DeleteStructureInstalmentsParams{TenantID: tid, StructureID: s.ID}); err != nil {
		return err
	}
	n, err := q.DeleteDraftStructure(ctx, db.DeleteDraftStructureParams{TenantID: tid, ID: s.ID, RowVersion: int32(s.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStructureStale
	}
	return nil
}
