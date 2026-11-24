package payment

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"unisys/internal/database"
	"unisys/internal/finance/payment/db"
	"unisys/internal/platform/ids"
	"unisys/internal/platform/money"
)

// PGStore persists the module through the sqlc code in ./db.
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func q(ctx context.Context) (*db.Queries, uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return db.New(database.Conn(ctx)), tid, nil
}

func seq32(s *int) *int32 {
	if s == nil {
		return nil
	}
	v := int32(*s)
	return &v
}

func xaf(v *int64) *money.XAF {
	if v == nil {
		return nil
	}
	m := money.XAF(*v)
	return &m
}

func int64p(v *money.XAF) *int64 {
	if v == nil {
		return nil
	}
	m := int64(*v)
	return &m
}

func strp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func fromPayment(r db.Payment) Payment {
	p := Payment{ID: r.ID, StudentID: r.StudentID, InvoiceID: r.InvoiceID, Amount: money.XAF(r.Amount), Channel: Channel(r.Channel),
		Status: Status(r.Status), Provider: r.Provider, ProviderRef: r.ProviderRef, FailureCode: r.FailureCode, InitiatedBy: r.InitiatedBy,
		ConfirmedAt: r.ConfirmedAt, CheckCount: int(r.CheckCount), NextCheckAt: r.NextCheckAt, Version: int(r.Version),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.InstalmentSeq != nil {
		s := int(*r.InstalmentSeq)
		p.InstalmentSeq = &s
	}
	if r.PayerMsisdn != nil {
		p.PayerMSISDN = *r.PayerMsisdn
	}
	return p
}

func (PGStore) Insert(ctx context.Context, p Payment) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertPayment(ctx, db.InsertPaymentParams{ID: p.ID, TenantID: tid, StudentID: p.StudentID, InvoiceID: p.InvoiceID,
		InstalmentSeq: seq32(p.InstalmentSeq), Amount: int64(p.Amount), Channel: string(p.Channel), PayerMsisdn: strp(p.PayerMSISDN),
		Status: string(p.Status), Provider: p.Provider, ProviderRef: p.ProviderRef, InitiatedBy: p.InitiatedBy, ConfirmedAt: p.ConfirmedAt,
		NextCheckAt: p.NextCheckAt, Version: int32(p.Version), CreatedAt: p.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrPendingExists
	}
	return err
}

func (PGStore) Get(ctx context.Context, id uuid.UUID, lock bool) (Payment, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Payment{}, err
	}
	var r db.Payment
	if lock {
		r, err = dbq.GetPaymentForUpdate(ctx, db.GetPaymentForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetPayment(ctx, db.GetPaymentParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrNotFound
	}
	if err != nil {
		return Payment{}, err
	}
	return fromPayment(r), nil
}

func (PGStore) PendingFor(ctx context.Context, invoiceID uuid.UUID, seq *int) (*Payment, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	var key int32
	if seq != nil {
		key = int32(*seq)
	}
	r, err := dbq.PendingForInstalment(ctx, db.PendingForInstalmentParams{TenantID: tid, InvoiceID: invoiceID, InstalmentSeq: &key})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := fromPayment(r)
	return &p, nil
}

func (PGStore) ListForStudent(ctx context.Context, studentID uuid.UUID, limit int) ([]Payment, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ListStudentPayments(ctx, db.ListStudentPaymentsParams{TenantID: tid, StudentID: studentID, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Payment, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromPayment(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, p Payment, previous int) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdatePayment(ctx, db.UpdatePaymentParams{TenantID: tid, ID: p.ID, Status: string(p.Status), ProviderRef: p.ProviderRef,
		FailureCode: p.FailureCode, ConfirmedAt: p.ConfirmedAt, CheckCount: int32(p.CheckCount), NextCheckAt: p.NextCheckAt,
		Version: int32(p.Version), UpdatedAt: p.UpdatedAt, PreviousVersion: int32(previous)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStale
	}
	return nil
}

func (PGStore) LogCallback(ctx context.Context, cb Callback) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertCallback(ctx, db.InsertCallbackParams{ID: ids.New(), TenantID: tid, PaymentID: cb.PaymentID, Provider: cb.Provider,
		ProviderRef: strp(cb.ProviderRef), State: cb.State, Body: cb.Body})
}

type keyBody struct {
	PaymentID uuid.UUID `json:"paymentId"`
}

func (PGStore) FindKey(ctx context.Context, key string) (*IdempotencyRecord, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	var rec IdempotencyRecord
	var body []byte
	err = database.Conn(ctx).QueryRow(ctx, `select user_id, request_hash, response_body from idempotency_keys
		where tenant_id = $1 and key = $2`, tid, key).Scan(&rec.UserID, &rec.Hash, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var b keyBody
	if err := json.Unmarshal(body, &b); err != nil {
		return nil, err
	}
	rec.PaymentID = b.PaymentID
	return &rec, nil
}

// ClaimKey stores the key, or returns what it already stands for. A concurrent request with the
// same key waits here until the first commits.
func (PGStore) ClaimKey(ctx context.Context, key string, r IdempotencyRecord) (IdempotencyRecord, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return IdempotencyRecord{}, err
	}
	body, err := json.Marshal(keyBody{r.PaymentID})
	if err != nil {
		return IdempotencyRecord{}, err
	}
	row, err := dbq.ClaimIdempotencyKey(ctx, db.ClaimIdempotencyKeyParams{TenantID: tid, Key: key, UserID: r.UserID, RequestHash: r.Hash, ResponseBody: body})
	if err != nil {
		return IdempotencyRecord{}, err
	}
	var b keyBody
	if err := json.Unmarshal(row.ResponseBody, &b); err != nil {
		return IdempotencyRecord{}, err
	}
	return IdempotencyRecord{UserID: row.UserID, PaymentID: b.PaymentID, Hash: row.RequestHash}, nil
}

// ---------- bank slips ----------

func fromSlip(r db.BankSlip) BankSlip {
	return BankSlip{ID: r.ID, StudentID: r.StudentID, InvoiceID: r.InvoiceID, BankCode: r.BankCode, Branch: r.Branch, Reference: r.BankReference,
		Amount: money.XAF(r.Amount), ConfirmedAmount: xaf(r.ConfirmedAmount), PaidOn: r.PaidOn, FileKey: r.FileKey, Status: SlipStatus(r.Status),
		SubmittedBy: r.SubmittedBy, ConfirmedBy: r.ConfirmedBy, ConfirmedAt: r.ConfirmedAt, StatementRef: r.StatementLineRef, ApprovedBy: r.ApprovedBy,
		ApprovedAt: r.ApprovedAt, RejectReason: r.RejectReason, PaymentID: r.PaymentID, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) InsertSlip(ctx context.Context, b BankSlip) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertSlip(ctx, db.InsertSlipParams{ID: b.ID, TenantID: tid, StudentID: b.StudentID, InvoiceID: b.InvoiceID, BankCode: b.BankCode,
		Branch: b.Branch, BankReference: b.Reference, Amount: int64(b.Amount), ConfirmedAmount: int64p(b.ConfirmedAmount), PaidOn: b.PaidOn,
		FileKey: b.FileKey, Status: string(b.Status), SubmittedBy: b.SubmittedBy, ConfirmedBy: b.ConfirmedBy, ConfirmedAt: b.ConfirmedAt,
		StatementLineRef: b.StatementRef, Version: int32(b.Version), CreatedAt: b.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrDuplicateRef
	}
	return err
}

func (PGStore) GetSlip(ctx context.Context, id uuid.UUID, lock bool) (BankSlip, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return BankSlip{}, err
	}
	var r db.BankSlip
	if lock {
		r, err = dbq.GetSlipForUpdate(ctx, db.GetSlipForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetSlip(ctx, db.GetSlipParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return BankSlip{}, ErrSlipNotFound
	}
	if err != nil {
		return BankSlip{}, err
	}
	return fromSlip(r), nil
}

func (PGStore) SlipByReference(ctx context.Context, bank, reference string) (*BankSlip, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	r, err := dbq.GetSlipByReference(ctx, db.GetSlipByReferenceParams{TenantID: tid, BankCode: bank, BankReference: reference})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b := fromSlip(r)
	return &b, nil
}

func (PGStore) ListSlips(ctx context.Context, status *SlipStatus, student *uuid.UUID, limit int) ([]BankSlip, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListSlipsParams{TenantID: tid, StudentID: student, RowLimit: int32(limit)}
	if status != nil {
		st := string(*status)
		p.Status = &st
	}
	rows, err := dbq.ListSlips(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]BankSlip, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromSlip(r))
	}
	return out, nil
}

func (PGStore) UpdateSlip(ctx context.Context, b BankSlip, previous int) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateSlip(ctx, db.UpdateSlipParams{TenantID: tid, ID: b.ID, Branch: b.Branch, BankCode: b.BankCode, BankReference: b.Reference,
		Amount: int64(b.Amount), ConfirmedAmount: int64p(b.ConfirmedAmount), PaidOn: b.PaidOn, FileKey: b.FileKey, Status: string(b.Status),
		ConfirmedBy: b.ConfirmedBy, ConfirmedAt: b.ConfirmedAt, StatementLineRef: b.StatementRef, ApprovedBy: b.ApprovedBy, ApprovedAt: b.ApprovedAt,
		RejectReason: b.RejectReason, PaymentID: b.PaymentID, Version: int32(b.Version), UpdatedAt: b.UpdatedAt, PreviousVersion: int32(previous)})
	if database.IsUniqueViolation(err) {
		return ErrDuplicateRef
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStale
	}
	return nil
}

// ---------- statement lines ----------

func fromLine(r db.BankStatementLine) StatementLine {
	return StatementLine{ID: r.ID, BankCode: r.BankCode, Reference: r.Reference, Amount: money.XAF(r.Amount), PaidOn: r.PaidOn, Status: LineStatus(r.Status),
		SlipID: r.SlipID, Note: r.Note, ImportedBy: r.ImportedBy, ResolvedBy: r.ResolvedBy, ImportedAt: r.ImportedAt, ResolvedAt: r.ResolvedAt, Version: int(r.Version)}
}

func (PGStore) InsertLine(ctx context.Context, l StatementLine) (bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	n, err := dbq.InsertLine(ctx, db.InsertLineParams{ID: l.ID, TenantID: tid, BankCode: l.BankCode, Reference: l.Reference, Amount: int64(l.Amount),
		PaidOn: l.PaidOn, ImportedBy: l.ImportedBy, ImportedAt: l.ImportedAt})
	return n == 1, err
}

func (PGStore) GetLine(ctx context.Context, id uuid.UUID, lock bool) (StatementLine, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return StatementLine{}, err
	}
	var r db.BankStatementLine
	if lock {
		r, err = dbq.GetLineForUpdate(ctx, db.GetLineForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetLine(ctx, db.GetLineParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return StatementLine{}, ErrLineNotFound
	}
	if err != nil {
		return StatementLine{}, err
	}
	return fromLine(r), nil
}

func (PGStore) LineByReference(ctx context.Context, bank, reference string) (*StatementLine, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	r, err := dbq.GetLineByReference(ctx, db.GetLineByReferenceParams{TenantID: tid, BankCode: bank, Reference: reference})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l := fromLine(r)
	return &l, nil
}

func (PGStore) ListLines(ctx context.Context, status *LineStatus, limit int) ([]StatementLine, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListLinesParams{TenantID: tid, RowLimit: int32(limit)}
	if status != nil {
		st := string(*status)
		p.Status = &st
	}
	rows, err := dbq.ListLines(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]StatementLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromLine(r))
	}
	return out, nil
}

// likeText is a search typed by a person, its LIKE wildcards taken literally; nil when empty.
func likeText(s string) *string {
	if s == "" {
		return nil
	}
	s = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
	return &s
}

func textOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func statusTexts(sts []SlipStatus) []string {
	out := make([]string, len(sts))
	for i, s := range sts {
		out[i] = string(s)
	}
	return out
}

func (PGStore) PageSlips(ctx context.Context, f SlipQuery, student *uuid.UUID) ([]BankSlip, int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, 0, err
	}
	sts, bank, search := statusTexts(f.Statuses), textOrNil(f.Bank), likeText(f.Search)
	rows, err := dbq.PageSlips(ctx, db.PageSlipsParams{TenantID: tid, Statuses: sts, BankCode: bank, Search: search, StudentID: student,
		Newest: f.Newest, RowOffset: int32(f.Offset), RowLimit: int32(f.Limit)})
	if err != nil {
		return nil, 0, err
	}
	n, err := dbq.CountSlips(ctx, db.CountSlipsParams{TenantID: tid, Statuses: sts, BankCode: bank, Search: search, StudentID: student})
	if err != nil {
		return nil, 0, err
	}
	out := make([]BankSlip, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromSlip(r))
	}
	return out, int(n), nil
}

func (PGStore) SlipFacets(ctx context.Context, statuses []SlipStatus) ([]SlipFacet, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.SlipFacets(ctx, db.SlipFacetsParams{TenantID: tid, Statuses: statusTexts(statuses)})
	if err != nil {
		return nil, err
	}
	out := make([]SlipFacet, 0, len(rows))
	for _, r := range rows {
		out = append(out, SlipFacet{Bank: r.BankCode, Status: SlipStatus(r.Status), N: int(r.N)})
	}
	return out, nil
}

func (PGStore) PageLines(ctx context.Context, f LineQuery) ([]StatementLine, int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, 0, err
	}
	bank, search := textOrNil(f.Bank), likeText(f.Search)
	rows, err := dbq.PageLines(ctx, db.PageLinesParams{TenantID: tid, Status: string(f.Status), BankCode: bank, Search: search,
		RowOffset: int32(f.Offset), RowLimit: int32(f.Limit)})
	if err != nil {
		return nil, 0, err
	}
	n, err := dbq.CountLines(ctx, db.CountLinesParams{TenantID: tid, Status: string(f.Status), BankCode: bank, Search: search})
	if err != nil {
		return nil, 0, err
	}
	out := make([]StatementLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromLine(r))
	}
	return out, int(n), nil
}

func (PGStore) LineBanks(ctx context.Context, status LineStatus) (map[string]int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.LineBanks(ctx, db.LineBanksParams{TenantID: tid, Status: string(status)})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.BankCode] = int(r.N)
	}
	return out, nil
}

func (PGStore) UpdateLine(ctx context.Context, l StatementLine, previous int) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateLine(ctx, db.UpdateLineParams{TenantID: tid, ID: l.ID, Status: string(l.Status), SlipID: l.SlipID, Note: l.Note,
		ResolvedBy: l.ResolvedBy, ResolvedAt: l.ResolvedAt, Version: int32(l.Version), PreviousVersion: int32(previous)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStale
	}
	return nil
}

// ---------- receipts ----------

func fromReceipt(r db.Receipt) (Receipt, error) {
	out := Receipt{ID: r.ID, PaymentID: r.PaymentID, StudentID: r.StudentID, Number: r.Number, VerificationCode: r.VerificationCode, HolderName: r.HolderName,
		Matricule: r.Matricule, Amount: money.XAF(r.Amount), Channel: Channel(r.Channel), BalanceAfter: money.XAF(r.BalanceAfter), Status: r.Status, IssuedAt: r.IssuedAt}
	return out, json.Unmarshal(r.Allocations, &out.Parts)
}

func (PGStore) NextReceiptValue(ctx context.Context, year int) (int64, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	return dbq.NextReceiptValue(ctx, db.NextReceiptValueParams{TenantID: tid, Year: int32(year)})
}

func (PGStore) InsertReceipt(ctx context.Context, r Receipt) (bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	parts, err := json.Marshal(r.Parts)
	if err != nil {
		return false, err
	}
	n, err := dbq.InsertReceipt(ctx, db.InsertReceiptParams{ID: r.ID, TenantID: tid, PaymentID: r.PaymentID, Number: r.Number, VerificationCode: r.VerificationCode,
		StudentID: r.StudentID, HolderName: r.HolderName, Matricule: r.Matricule, Amount: int64(r.Amount), Channel: string(r.Channel), Allocations: parts,
		BalanceAfter: int64(r.BalanceAfter), IssuedAt: r.IssuedAt})
	return n == 1, err
}

func (PGStore) ReceiptForPayment(ctx context.Context, paymentID uuid.UUID) (*Receipt, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	r, err := dbq.GetReceiptByPayment(ctx, db.GetReceiptByPaymentParams{TenantID: tid, PaymentID: paymentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := fromReceipt(r)
	return &out, err
}

func (PGStore) GetReceipt(ctx context.Context, id uuid.UUID) (Receipt, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Receipt{}, err
	}
	r, err := dbq.GetReceipt(ctx, db.GetReceiptParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, ErrReceiptNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	return fromReceipt(r)
}

func (PGStore) ReceiptByCode(ctx context.Context, code string) (Receipt, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Receipt{}, err
	}
	r, err := dbq.GetReceiptByCode(ctx, db.GetReceiptByCodeParams{TenantID: tid, VerificationCode: code})
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, ErrReceiptNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	return fromReceipt(r)
}

func (PGStore) ListReceipts(ctx context.Context, studentID uuid.UUID, limit int) ([]Receipt, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ListStudentReceipts(ctx, db.ListStudentReceiptsParams{TenantID: tid, StudentID: studentID, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(rows))
	for _, r := range rows {
		x, err := fromReceipt(r)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

func (PGStore) Reconciliation(ctx context.Context, dayStart, dayEnd time.Time) (Reconciliation, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Reconciliation{}, err
	}
	r, err := dbq.ReconciliationCounts(ctx, db.ReconciliationCountsParams{TenantID: tid, DayStart: dayStart, DayEnd: dayEnd})
	if err != nil {
		return Reconciliation{}, err
	}
	none := func(t time.Time) time.Time {
		if t.Year() <= 1 {
			return time.Time{}
		}
		return t
	}
	return Reconciliation{UnmatchedLines: int(r.UnmatchedLines), SlipsToCheck: int(r.SlipsToCheck), SlipsToApprove: int(r.SlipsToApprove),
		PaymentsPending: int(r.PaymentsPending), ConfirmedToday: int(r.ConfirmedToday), ConfirmedTodayAmount: money.XAF(r.ConfirmedTodayAmount),
		OldestUnmatched: none(r.OldestUnmatched), OldestSlip: none(r.OldestSlip), OldestPending: none(r.OldestPending)}, nil
}

// ---------- routes (platform role) ----------

// PGRoutes reads the narrow columns the platform role may see across schools.
type PGRoutes struct{ pool *pgxpool.Pool }

func NewRoutes(pool *pgxpool.Pool) PGRoutes { return PGRoutes{pool} }

func (r PGRoutes) TenantOf(ctx context.Context, paymentID uuid.UUID) (uuid.UUID, error) {
	var tid uuid.UUID
	err := r.pool.QueryRow(ctx, `select tenant_id from payments where id = $1`, paymentID).Scan(&tid)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return tid, err
}

func (r PGRoutes) DueForCheck(ctx context.Context, now time.Time, limit int) ([]Route, error) {
	rows, err := r.pool.Query(ctx, `select id, tenant_id from payments
		where next_check_at is not null and next_check_at <= $1 order by next_check_at limit $2`, now, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Route, error) {
		var x Route
		return x, row.Scan(&x.PaymentID, &x.TenantID)
	})
}
