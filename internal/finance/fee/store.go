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
	return loadOne(ctx, q, tid, r, err)
}

// ForStudentYearForUpdate is the student's invoice for a year, locked. ErrNoInvoice if none.
func (PGStore) ForStudentYearForUpdate(ctx context.Context, studentID, yearID uuid.UUID) (*Invoice, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	r, err := q.GetInvoiceForYearForUpdate(ctx, db.GetInvoiceForYearForUpdateParams{TenantID: tid, StudentID: studentID, AcademicYearID: yearID})
	return loadOne(ctx, q, tid, r, err)
}

// InvoiceForUpdate loads an invoice and locks it, so changes to it run one at a time.
func (PGStore) Invoice(ctx context.Context, id uuid.UUID) (*Invoice, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	r, err := q.GetInvoice(ctx, db.GetInvoiceParams{TenantID: tid, ID: id})
	return loadOne(ctx, q, tid, r, err)
}

func (PGStore) InvoiceForUpdate(ctx context.Context, id uuid.UUID) (*Invoice, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	r, err := q.GetInvoiceForUpdate(ctx, db.GetInvoiceForUpdateParams{TenantID: tid, ID: id})
	return loadOne(ctx, q, tid, r, err)
}

func loadOne(ctx context.Context, q *db.Queries, tid uuid.UUID, r db.Invoice, err error) (*Invoice, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoInvoice
	}
	if err != nil {
		return nil, err
	}
	inv := invoiceFrom(r)
	return inv, loadInvoices(ctx, q, tid, []*Invoice{inv})
}

func invoiceFrom(r db.Invoice) *Invoice {
	return &Invoice{ID: r.ID, StudentID: r.StudentID, YearID: r.AcademicYearID, StructureID: r.StructureID,
		Status: InvoiceStatus(r.Status), Version: int(r.Version), storedVersion: int(r.Version), Credited: money.XAF(r.Credited), IssuedAt: r.IssuedAt,
		Rules: rulesFrom(r.PenaltyAmount, r.PenaltyType, r.PenaltyAfterDays, r.PenaltyMode, r.PenaltyCap,
			r.HoldGraceDays, r.HoldIgnoreBelow, r.HoldBlocks, r.HoldLiftRoles, r.HoldReasons)}
}

func rulesFrom(amount *int64, typ *string, after *int32, mode *string, cap *int64, grace int32, ignore int64,
	blocks, roles, reasons []string) StructureRules {
	r := StructureRules{Holds: HoldSettings{GraceDays: int(grace), IgnoreBelow: money.XAF(ignore), Blocks: nonNil(blocks),
		LiftRoles: nonNil(roles), Reasons: nonNil(reasons)}}
	if amount != nil && typ != nil && after != nil && mode != nil {
		p := &Penalty{Amount: *amount, Type: PenaltyType(*typ), AfterDays: int(*after), Mode: PenaltyMode(*mode)}
		if cap != nil {
			p.Cap = money.XAF(*cap)
		}
		r.Penalty = p
	}
	return r
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// rulesParams are the penalty and hold columns of a structure or invoice.
type rulesParams struct {
	amount, cap        *int64
	typ, mode          *string
	after              *int32
	grace              int32
	ignore             int64
	blocks, roles, why []string
}

func paramsOf(r StructureRules) rulesParams {
	out := rulesParams{grace: int32(r.Holds.GraceDays), ignore: int64(r.Holds.IgnoreBelow), blocks: nonNil(r.Holds.Blocks),
		roles: nonNil(r.Holds.LiftRoles), why: nonNil(r.Holds.Reasons)}
	if p := r.Penalty; p != nil {
		a, t, d, m := p.Amount, string(p.Type), int32(p.AfterDays), string(p.Mode)
		out.amount, out.typ, out.after, out.mode = &a, &t, &d, &m
		if p.Cap > 0 {
			c := int64(p.Cap)
			out.cap = &c
		}
	}
	return out
}

// loadInvoices fills in the lines, instalments, allocations and approved waivers.
func loadInvoices(ctx context.Context, q *db.Queries, tid uuid.UUID, invs []*Invoice) error {
	if len(invs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(invs))
	at := make(map[uuid.UUID]*Invoice, len(invs))
	for i, inv := range invs {
		ids[i], at[inv.ID] = inv.ID, inv
	}
	lines, err := q.ListInvoiceLines(ctx, db.ListInvoiceLinesParams{TenantID: tid, InvoiceIds: ids})
	if err != nil {
		return err
	}
	for _, l := range lines {
		line := Line{Item: l.ItemCode, Amount: money.XAF(l.Amount), Kind: LineKind(l.Kind), Label: l.Label, RefID: l.RefID, AddedAt: l.AddedAt}
		if l.Seq != nil {
			line.Seq = int(*l.Seq)
		}
		at[l.InvoiceID].Lines = append(at[l.InvoiceID].Lines, line)
	}
	ins, err := q.ListInvoiceInstalments(ctx, db.ListInvoiceInstalmentsParams{TenantID: tid, InvoiceIds: ids})
	if err != nil {
		return err
	}
	for _, in := range ins {
		at[in.InvoiceID].Instalments = append(at[in.InvoiceID].Instalments, Instalment{Seq: int(in.Seq), Amount: money.XAF(in.Amount),
			DueOn: in.DueOn, BlocksRegistration: in.BlocksRegistration, OverdueAt: in.OverdueAt})
	}
	allocs, err := q.ListInvoiceAllocations(ctx, db.ListInvoiceAllocationsParams{TenantID: tid, InvoiceIds: ids})
	if err != nil {
		return err
	}
	for _, a := range allocs {
		at[a.InvoiceID].Allocations = append(at[a.InvoiceID].Allocations, Allocation{PaymentID: a.PaymentID, Seq: int(a.Seq),
			Amount: money.XAF(a.Amount), At: a.AllocatedAt, Source: a.Source})
	}
	ws, err := q.ListApprovedWaivers(ctx, db.ListApprovedWaiversParams{TenantID: tid, InvoiceIds: ids})
	if err != nil {
		return err
	}
	for _, w := range ws {
		at[w.InvoiceID].Waivers = append(at[w.InvoiceID].Waivers, AppliedWaiver{ID: w.ID, Sponsor: w.Sponsor,
			Amount: money.XAF(w.Amount), Lines: nonNil(w.Lines)})
	}
	return nil
}

// SaveAllocations appends the new allocations and writes the invoice's status and version.
func (s PGStore) SaveAllocations(ctx context.Context, inv *Invoice, added []Allocation) error {
	return s.SaveInvoice(ctx, inv, InvoiceChange{Allocations: added})
}

// InsertInvoice writes a new invoice with its lines and instalments.
func (PGStore) InsertInvoice(ctx context.Context, inv *Invoice) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	p := paramsOf(inv.Rules)
	err = q.InsertInvoice(ctx, db.InsertInvoiceParams{ID: inv.ID, TenantID: tid, StudentID: inv.StudentID, AcademicYearID: inv.YearID,
		StructureID: inv.StructureID, Status: string(inv.Status), Total: int64(inv.Total()), Version: int32(inv.Version),
		IssuedAt: inv.IssuedAt, PenaltyAmount: p.amount, PenaltyType: p.typ, PenaltyAfterDays: p.after, PenaltyMode: p.mode,
		PenaltyCap: p.cap, HoldGraceDays: p.grace, HoldIgnoreBelow: p.ignore, HoldBlocks: p.blocks, HoldLiftRoles: p.roles,
		HoldReasons: p.why, Credited: int64(inv.Credited)})
	if database.IsUniqueViolation(err) {
		return ErrInvoiceExists
	}
	if err != nil {
		return err
	}
	if err := insertLines(ctx, q, tid, inv.ID, inv.Lines); err != nil {
		return err
	}
	for _, in := range inv.Instalments {
		if err := q.InsertInvoiceInstalment(ctx, db.InsertInvoiceInstalmentParams{TenantID: tid, InvoiceID: inv.ID, Seq: int32(in.Seq),
			Amount: int64(in.Amount), DueOn: in.DueOn, BlocksRegistration: in.BlocksRegistration}); err != nil {
			return err
		}
	}
	if err := insertAllocations(ctx, q, tid, inv.ID, inv.Allocations); err != nil {
		return err
	}
	inv.storedVersion = inv.Version
	return nil
}

func insertLines(ctx context.Context, q *db.Queries, tid, invoice uuid.UUID, lines []Line) error {
	for _, l := range lines {
		var seq *int32
		if l.Seq != 0 {
			n := int32(l.Seq)
			seq = &n
		}
		kind := l.Kind
		if kind == "" {
			kind = LineCharge
		}
		if err := q.InsertInvoiceLine(ctx, db.InsertInvoiceLineParams{TenantID: tid, InvoiceID: invoice, ItemCode: l.Item,
			Amount: int64(l.Amount), Kind: string(kind), Label: l.Label, Seq: seq, RefID: l.RefID, AddedAt: l.AddedAt}); err != nil {
			return err
		}
	}
	return nil
}

func insertAllocations(ctx context.Context, q *db.Queries, tid, invoice uuid.UUID, allocs []Allocation) error {
	for _, a := range allocs {
		src := a.Source
		if src == "" {
			src = SourcePayment
		}
		if err := q.InsertAllocation(ctx, db.InsertAllocationParams{TenantID: tid, InvoiceID: invoice, PaymentID: a.PaymentID,
			Seq: int32(a.Seq), Amount: int64(a.Amount), AllocatedAt: a.At, Source: src}); err != nil {
			return err
		}
	}
	return nil
}

// SaveInvoice appends what changed and writes the invoice row (optimistic lock).
func (PGStore) SaveInvoice(ctx context.Context, inv *Invoice, change InvoiceChange) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	if err := insertLines(ctx, q, tid, inv.ID, change.Lines); err != nil {
		return err
	}
	if err := insertAllocations(ctx, q, tid, inv.ID, change.Allocations); err != nil {
		return err
	}
	for _, seq := range change.Overdue {
		var at *time.Time
		for _, in := range inv.Instalments {
			if in.Seq == seq {
				at = in.OverdueAt
			}
		}
		if err := q.MarkInstalmentOverdue(ctx, db.MarkInstalmentOverdueParams{TenantID: tid, InvoiceID: inv.ID, Seq: int32(seq), OverdueAt: at}); err != nil {
			return err
		}
	}
	n, err := q.UpdateInvoice(ctx, db.UpdateInvoiceParams{TenantID: tid, ID: inv.ID, Status: string(inv.Status), Version: int32(inv.Version),
		PrevVersion: int32(inv.storedVersion), Total: int64(inv.Total()), Credited: int64(inv.Credited)})
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.Conflict(apperr.CodeConflict)
	}
	inv.storedVersion = inv.Version
	return nil
}

func (PGStore) OverdueCandidates(ctx context.Context, today time.Time) ([]uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).OverdueCandidates(ctx, db.OverdueCandidatesParams{TenantID: tid, Today: today})
}

func (PGStore) YearInvoices(ctx context.Context, yearID uuid.UUID) ([]InvoiceHead, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	rows, err := q.ListYearInvoices(ctx, db.ListYearInvoicesParams{TenantID: tid, AcademicYearID: yearID})
	if err != nil {
		return nil, err
	}
	out := make([]InvoiceHead, 0, len(rows))
	invs := make([]*Invoice, 0, len(rows))
	for _, r := range rows {
		inv := invoiceFrom(r.Invoice)
		invs = append(invs, inv)
		out = append(out, InvoiceHead{Invoice: inv, ProgrammeID: r.ProgrammeID, Level: int(r.Level), Category: r.Category})
	}
	return out, loadInvoices(ctx, q, tid, invs)
}

// ---------- fee structures (A-09) ----------

func (PGStore) InsertStructure(ctx context.Context, s Structure) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	p := paramsOf(s.Rules)
	err = db.New(database.Conn(ctx)).InsertStructure(ctx, db.InsertStructureParams{ID: s.ID, TenantID: tid,
		AcademicYearID: s.YearID, ProgrammeID: s.ProgrammeID, Level: int32(s.Level), Category: s.Category,
		Version: int32(s.Number), Status: string(s.Status), RowVersion: int32(s.Version), CreatedAt: s.CreatedAt,
		PenaltyAmount: p.amount, PenaltyType: p.typ, PenaltyAfterDays: p.after, PenaltyMode: p.mode, PenaltyCap: p.cap,
		HoldGraceDays: p.grace, HoldIgnoreBelow: p.ignore, HoldBlocks: p.blocks, HoldLiftRoles: p.roles, HoldReasons: p.why})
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

func structureFrom(r db.FeeStructure) Structure {
	return Structure{ID: r.ID, YearID: r.AcademicYearID, ProgrammeID: r.ProgrammeID, Level: int(r.Level), Category: r.Category,
		Number: int(r.Version), Status: StructureStatus(r.Status), PublishedAt: r.PublishedAt, PublishedBy: r.PublishedBy,
		Version: int(r.RowVersion), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Rules: rulesFrom(r.PenaltyAmount, r.PenaltyType, r.PenaltyAfterDays, r.PenaltyMode, r.PenaltyCap,
			r.HoldGraceDays, r.HoldIgnoreBelow, r.HoldBlocks, r.HoldLiftRoles, r.HoldReasons)}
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
	var r db.FeeStructure
	if lock {
		r, err = q.GetStructureForUpdate(ctx, db.GetStructureForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = q.GetStructure(ctx, db.GetStructureParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Structure{}, ErrStructureNotFound
	}
	if err != nil {
		return Structure{}, err
	}
	one := []Structure{structureFrom(r)}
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
		out = append(out, structureFrom(r))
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
	one := []Structure{structureFrom(r)}
	if err := loadContents(ctx, tid, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// PublishedFor is the structure in force for s's key, not locked (reads). nil if none.
func (PGStore) PublishedFor(ctx context.Context, s Structure) (*Structure, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := db.New(database.Conn(ctx)).PublishedStructure(ctx, db.PublishedStructureParams{
		TenantID: tid, AcademicYearID: s.YearID, ProgrammeID: s.ProgrammeID, Level: int32(s.Level), Category: s.Category})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	one := []Structure{structureFrom(r)}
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
	p := paramsOf(s.Rules)
	n, err := db.New(database.Conn(ctx)).UpdateStructure(ctx, db.UpdateStructureParams{TenantID: tid, ID: s.ID,
		Status: string(s.Status), PublishedAt: s.PublishedAt, PublishedBy: s.PublishedBy,
		RowVersion: int32(s.Version), UpdatedAt: s.UpdatedAt,
		PenaltyAmount: p.amount, PenaltyType: p.typ, PenaltyAfterDays: p.after, PenaltyMode: p.mode, PenaltyCap: p.cap,
		HoldGraceDays: p.grace, HoldIgnoreBelow: p.ignore, HoldBlocks: p.blocks, HoldLiftRoles: p.roles, HoldReasons: p.why})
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

// ---------- second slice (LLD M17 §10.1) ----------

// Credit ledger, students without an invoice, waivers, scholarship schemes and awards.

// ---------- credit ----------

func (PGStore) LockCredit(ctx context.Context, studentID uuid.UUID) error {
	return db.New(database.Conn(ctx)).LockStudentCredit(ctx, studentID)
}

func (PGStore) CreditBalance(ctx context.Context, studentID uuid.UUID) (money.XAF, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CreditBalance(ctx, db.CreditBalanceParams{TenantID: tid, StudentID: studentID})
	return money.XAF(n), err
}

func (PGStore) CreditBalances(ctx context.Context, studentIDs []uuid.UUID) (map[uuid.UUID]money.XAF, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CreditBalances(ctx, db.CreditBalancesParams{TenantID: tid, StudentIds: nonNil(studentIDs)})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]money.XAF, len(rows))
	for _, r := range rows {
		out[r.StudentID] = money.XAF(r.Balance)
	}
	return out, nil
}

func (PGStore) CreditEntries(ctx context.Context, studentID uuid.UUID) ([]CreditEntry, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CreditEntries(ctx, db.CreditEntriesParams{TenantID: tid, StudentID: studentID})
	if err != nil {
		return nil, err
	}
	out := make([]CreditEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, CreditEntry{ID: r.ID, StudentID: r.StudentID, Amount: money.XAF(r.Amount), Kind: r.Kind,
			SourceRef: r.SourceRef, InvoiceID: r.InvoiceID, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

func (PGStore) InsertCredit(ctx context.Context, e CreditEntry) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	n, err := db.New(database.Conn(ctx)).InsertCredit(ctx, db.InsertCreditParams{ID: e.ID, TenantID: tid, StudentID: e.StudentID,
		Amount: int64(e.Amount), Kind: e.Kind, SourceRef: e.SourceRef, InvoiceID: e.InvoiceID, CreatedAt: e.CreatedAt})
	return n == 1, err
}

// ---------- students without an invoice ----------

func (PGStore) RecordGap(ctx context.Context, g Gap) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).RecordGap(ctx, db.RecordGapParams{TenantID: tid, StudentID: g.StudentID, AcademicYearID: g.YearID,
		ProgrammeID: g.ProgrammeID, Level: int32(g.Level), Category: g.Category, Reason: g.Reason, RecordedAt: g.RecordedAt})
}

func (PGStore) DeleteGap(ctx context.Context, studentID, yearID uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).DeleteGap(ctx, db.DeleteGapParams{TenantID: tid, StudentID: studentID, AcademicYearID: yearID})
}

func (PGStore) ListGaps(ctx context.Context, yearID uuid.UUID) ([]Gap, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListGaps(ctx, db.ListGapsParams{TenantID: tid, AcademicYearID: yearID})
	if err != nil {
		return nil, err
	}
	out := make([]Gap, 0, len(rows))
	for _, r := range rows {
		out = append(out, Gap{StudentID: r.StudentID, YearID: r.AcademicYearID, ProgrammeID: r.ProgrammeID, Level: int(r.Level),
			Category: r.Category, Reason: r.Reason, RecordedAt: r.RecordedAt})
	}
	return out, nil
}

// ---------- waivers ----------

func waiverFrom(r db.Waiver) Waiver {
	w := Waiver{ID: r.ID, InvoiceID: r.InvoiceID, Lines: nonNil(r.Lines), Amount: money.XAF(r.Amount), Sponsor: r.Sponsor,
		Reason: r.Reason, Status: WaiverStatus(r.Status), RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt,
		DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, RejectReason: r.RejectReason, Version: int(r.Version)}
	if r.StudentID != nil {
		w.StudentID = *r.StudentID
	}
	if r.PercentBp != nil {
		w.PercentBP = int(*r.PercentBp)
	}
	return w
}

func (PGStore) InsertWaiver(ctx context.Context, w Waiver) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	var pct *int32
	if w.PercentBP > 0 {
		n := int32(w.PercentBP)
		pct = &n
	}
	student := w.StudentID
	return db.New(database.Conn(ctx)).InsertWaiver(ctx, db.InsertWaiverParams{ID: w.ID, TenantID: tid, InvoiceID: w.InvoiceID,
		StudentID: &student, Sponsor: w.Sponsor, Reason: w.Reason, Amount: int64(w.Amount), Status: string(w.Status),
		RequestedBy: w.RequestedBy, RequestedAt: w.RequestedAt, Lines: w.Lines, PercentBp: pct, Version: int32(w.Version)})
}

func (PGStore) GetWaiver(ctx context.Context, id uuid.UUID, lock bool) (Waiver, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Waiver{}, err
	}
	q := db.New(database.Conn(ctx))
	var r db.Waiver
	if lock {
		r, err = q.GetWaiverForUpdate(ctx, db.GetWaiverForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = q.GetWaiver(ctx, db.GetWaiverParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Waiver{}, ErrWaiverNotFound
	}
	if err != nil {
		return Waiver{}, err
	}
	return waiverFrom(r), nil
}

func (PGStore) UpdateWaiver(ctx context.Context, w Waiver) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	var approved *uuid.UUID
	if w.Status == WaiverApproved {
		approved = w.DecidedBy
	}
	n, err := db.New(database.Conn(ctx)).UpdateWaiver(ctx, db.UpdateWaiverParams{TenantID: tid, ID: w.ID, Status: string(w.Status),
		ApprovedBy: approved, DecidedBy: w.DecidedBy, DecidedAt: w.DecidedAt, RejectReason: w.RejectReason, Version: int32(w.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrWaiverStale
	}
	return nil
}

func (PGStore) ListWaivers(ctx context.Context, f WaiverFilter, limit int) ([]Waiver, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListWaiversParams{TenantID: tid, InvoiceID: f.InvoiceID, StudentID: f.StudentID, RowLimit: int32(limit)}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	rows, err := db.New(database.Conn(ctx)).ListWaivers(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Waiver, 0, len(rows))
	for _, r := range rows {
		out = append(out, waiverFrom(r))
	}
	return out, nil
}

// ---------- scholarship schemes ----------

func int32p(p *int) *int32 {
	if p == nil {
		return nil
	}
	n := int32(*p)
	return &n
}

func intp(p *int32) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

func capParam(c money.XAF) *int64 {
	if c <= 0 {
		return nil
	}
	n := int64(c)
	return &n
}

func schemeFrom(r db.ScholarshipScheme) Scheme {
	s := Scheme{ID: r.ID, Code: r.Code, Name: r.Name, Type: SchemeType(r.Type), Value: r.Value, Items: nonNil(r.Items),
		Eligibility: Eligibility{MinLevel: intp(r.MinLevel), MaxLevel: intp(r.MaxLevel), Faculties: nonNil(r.FacultyIds),
			Programmes: nonNil(r.ProgrammeIds), Categories: nonNil(r.Categories), Sex: r.Sex, MinCGPA: intp(r.MinCgpa)},
		Renewal: Renewal(r.Renewal), FundedBy: r.FundedBy, Status: SchemeStatus(r.Status), ReturnReason: r.ReturnReason,
		CreatedBy: r.CreatedBy, SubmittedBy: r.SubmittedBy, SubmittedAt: r.SubmittedAt, ApprovedBy: r.ApprovedBy,
		ApprovedAt: r.ApprovedAt, ArchivedAt: r.ArchivedAt, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.BudgetCap != nil {
		s.BudgetCap = money.XAF(*r.BudgetCap)
	}
	return s
}

func (PGStore) InsertScheme(ctx context.Context, s Scheme) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	e := s.Eligibility
	err = db.New(database.Conn(ctx)).InsertScheme(ctx, db.InsertSchemeParams{ID: s.ID, TenantID: tid, Code: s.Code, Name: s.Name,
		Type: string(s.Type), Value: s.Value, Items: s.Items, MinLevel: int32p(e.MinLevel), MaxLevel: int32p(e.MaxLevel),
		FacultyIds: nonNil(e.Faculties), ProgrammeIds: nonNil(e.Programmes), Categories: nonNil(e.Categories), Sex: e.Sex,
		MinCgpa: int32p(e.MinCGPA), Renewal: string(s.Renewal), BudgetCap: capParam(s.BudgetCap), FundedBy: s.FundedBy,
		Status: string(s.Status), CreatedBy: s.CreatedBy, Version: int32(s.Version), CreatedAt: s.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrSchemeExists
	}
	return err
}

func (PGStore) GetScheme(ctx context.Context, id uuid.UUID, lock bool) (Scheme, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Scheme{}, err
	}
	q := db.New(database.Conn(ctx))
	var r db.ScholarshipScheme
	if lock {
		r, err = q.GetSchemeForUpdate(ctx, db.GetSchemeForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = q.GetScheme(ctx, db.GetSchemeParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Scheme{}, ErrSchemeNotFound
	}
	if err != nil {
		return Scheme{}, err
	}
	return schemeFrom(r), nil
}

func (PGStore) UpdateScheme(ctx context.Context, s Scheme) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	e := s.Eligibility
	n, err := db.New(database.Conn(ctx)).UpdateScheme(ctx, db.UpdateSchemeParams{TenantID: tid, ID: s.ID, Code: s.Code, Name: s.Name,
		Type: string(s.Type), Value: s.Value, Items: s.Items, MinLevel: int32p(e.MinLevel), MaxLevel: int32p(e.MaxLevel),
		FacultyIds: nonNil(e.Faculties), ProgrammeIds: nonNil(e.Programmes), Categories: nonNil(e.Categories), Sex: e.Sex,
		MinCgpa: int32p(e.MinCGPA), Renewal: string(s.Renewal), BudgetCap: capParam(s.BudgetCap), FundedBy: s.FundedBy,
		Status: string(s.Status), ReturnReason: s.ReturnReason, SubmittedBy: s.SubmittedBy, SubmittedAt: s.SubmittedAt,
		ApprovedBy: s.ApprovedBy, ApprovedAt: s.ApprovedAt, ArchivedAt: s.ArchivedAt, Version: int32(s.Version), UpdatedAt: s.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrSchemeExists
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrSchemeStale
	}
	return nil
}

func (PGStore) ListSchemes(ctx context.Context, status *SchemeStatus) ([]Scheme, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListSchemesParams{TenantID: tid}
	if status != nil {
		s := string(*status)
		p.Status = &s
	}
	rows, err := db.New(database.Conn(ctx)).ListSchemes(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Scheme, 0, len(rows))
	for _, r := range rows {
		out = append(out, schemeFrom(r))
	}
	return out, nil
}

// ---------- nominations and awards ----------

func (PGStore) InsertNomination(ctx context.Context, n Nomination) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertNomination(ctx, db.InsertNominationParams{ID: n.ID, TenantID: tid, SchemeID: n.SchemeID,
		AcademicYearID: n.YearID, FacultyID: n.FacultyID, Note: n.Note, NominatedBy: n.NominatedBy, NominatedAt: n.NominatedAt})
}

func nominationFrom(r db.ScholarshipNomination) Nomination {
	return Nomination{ID: r.ID, SchemeID: r.SchemeID, YearID: r.AcademicYearID, FacultyID: r.FacultyID, Note: r.Note,
		NominatedBy: r.NominatedBy, NominatedAt: r.NominatedAt}
}

func (PGStore) GetNomination(ctx context.Context, id uuid.UUID) (Nomination, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Nomination{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetNomination(ctx, db.GetNominationParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Nomination{}, ErrAwardNotFound
	}
	if err != nil {
		return Nomination{}, err
	}
	return nominationFrom(r), nil
}

func (PGStore) ListNominations(ctx context.Context, ids []uuid.UUID) ([]Nomination, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListNominations(ctx, db.ListNominationsParams{TenantID: tid, Ids: nonNil(ids)})
	if err != nil {
		return nil, err
	}
	out := make([]Nomination, 0, len(rows))
	for _, r := range rows {
		out = append(out, nominationFrom(r))
	}
	return out, nil
}

func awardFrom(r db.ScholarshipAward) Award {
	return Award{ID: r.ID, SchemeID: r.SchemeID, NominationID: r.NominationID, YearID: r.AcademicYearID, StudentID: r.StudentID,
		Amount: money.XAF(r.Amount), OverBudget: r.OverBudget, Status: AwardStatus(r.Status), NominatedBy: r.NominatedBy,
		DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, RejectReason: r.RejectReason, RevokeRequestedBy: r.RevokeRequestedBy,
		RevokeRequestedAt: r.RevokeRequestedAt, RevokeReason: r.RevokeReason, RevokedBy: r.RevokedBy, RevokedAt: r.RevokedAt,
		InvoiceID: r.InvoiceID, Version: int(r.Version), CreatedAt: r.CreatedAt}
}

func (PGStore) InsertAward(ctx context.Context, a Award) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertAward(ctx, db.InsertAwardParams{ID: a.ID, TenantID: tid, SchemeID: a.SchemeID,
		NominationID: a.NominationID, AcademicYearID: a.YearID, StudentID: a.StudentID, Amount: int64(a.Amount),
		OverBudget: a.OverBudget, Status: string(a.Status), NominatedBy: a.NominatedBy, Version: int32(a.Version), CreatedAt: a.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrAwardExists
	}
	return err
}

func (PGStore) GetAward(ctx context.Context, id uuid.UUID, lock bool) (Award, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Award{}, err
	}
	q := db.New(database.Conn(ctx))
	var r db.ScholarshipAward
	if lock {
		r, err = q.GetAwardForUpdate(ctx, db.GetAwardForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = q.GetAward(ctx, db.GetAwardParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Award{}, ErrAwardNotFound
	}
	if err != nil {
		return Award{}, err
	}
	return awardFrom(r), nil
}

func (PGStore) UpdateAward(ctx context.Context, a Award) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateAward(ctx, db.UpdateAwardParams{TenantID: tid, ID: a.ID, Amount: int64(a.Amount),
		Status: string(a.Status), DecidedBy: a.DecidedBy, DecidedAt: a.DecidedAt, RejectReason: a.RejectReason,
		RevokeRequestedBy: a.RevokeRequestedBy, RevokeRequestedAt: a.RevokeRequestedAt, RevokeReason: a.RevokeReason,
		RevokedBy: a.RevokedBy, RevokedAt: a.RevokedAt, InvoiceID: a.InvoiceID, Version: int32(a.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrSchemeStale
	}
	return nil
}

func (PGStore) ListAwards(ctx context.Context, f AwardFilter, limit int) ([]Award, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	statuses := make([]string, 0, len(f.Statuses))
	for _, s := range f.Statuses {
		statuses = append(statuses, string(s))
	}
	rows, err := db.New(database.Conn(ctx)).ListAwards(ctx, db.ListAwardsParams{TenantID: tid, SchemeID: f.SchemeID,
		NominationID: f.NominationID, AcademicYearID: f.YearID, StudentID: f.StudentID, Statuses: statuses, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Award, 0, len(rows))
	for _, r := range rows {
		out = append(out, awardFrom(r))
	}
	return out, nil
}

func (PGStore) SchemeSpend(ctx context.Context, yearID uuid.UUID) (map[uuid.UUID]SchemeSpend, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).SchemeSpend(ctx, db.SchemeSpendParams{TenantID: tid, AcademicYearID: yearID})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]SchemeSpend, len(rows))
	for _, r := range rows {
		out[r.SchemeID] = SchemeSpend{Spent: money.XAF(r.Spent), Pending: money.XAF(r.Pending), Recipients: int(r.Recipients), Nom: int(r.Nominated)}
	}
	return out, nil
}
