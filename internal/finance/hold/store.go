package hold

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/finance/hold/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func q(ctx context.Context) (*db.Queries, uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return db.New(database.Conn(ctx)), tid, nil
}

func (PGStore) ListActive(ctx context.Context, studentID uuid.UUID) ([]Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ListActiveHolds(ctx, db.ListActiveHoldsParams{TenantID: tid, StudentID: studentID})
	return fromRows(rows), err
}

func (PGStore) ForStudent(ctx context.Context, studentID uuid.UUID) ([]Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ListStudentHolds(ctx, db.ListStudentHoldsParams{TenantID: tid, StudentID: studentID})
	return fromRows(rows), err
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return Hold{}, err
	}
	r, err := qs.GetHold(ctx, db.GetHoldParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return Hold{}, err
	}
	r, err := qs.GetHoldForUpdate(ctx, db.GetHoldForUpdateParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) ActiveFromInvoice(ctx context.Context, studentID, invoiceID uuid.UUID) ([]Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ListActiveFromSource(ctx, db.ListActiveFromSourceParams{TenantID: tid,
		StudentID: studentID, SourcePrefix: invoiceID.String()})
	return fromRows(rows), err
}

func (PGStore) ActiveFeeHolds(ctx context.Context) ([]Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ListActiveFeeHolds(ctx, tid)
	return fromRows(rows), err
}

func (PGStore) Insert(ctx context.Context, h Hold) (bool, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	n, err := qs.InsertHold(ctx, db.InsertHoldParams{ID: h.ID, TenantID: tid, StudentID: h.StudentID, Kind: string(h.Kind),
		Blocks: blockStrings(h.Blocks), SourceType: h.SourceType, SourceRef: h.SourceRef, Reason: h.Reason, Note: h.Note,
		PlacedBy: h.PlacedBy, LiftRoles: nonNil(h.LiftRoles), PlacedAt: h.PlacedAt, Until: h.Until})
	return n == 1, err
}

func (PGStore) Lift(ctx context.Context, h Hold) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := qs.LiftHoldVersioned(ctx, db.LiftHoldVersionedParams{TenantID: tid, ID: h.ID, LiftedAt: h.LiftedAt,
		LiftedBy: h.LiftedBy, LiftReason: h.LiftReason, Version: int32(h.Version - 1)})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) Expired(ctx context.Context, today time.Time) ([]uuid.UUID, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return qs.ExpiredHolds(ctx, db.ExpiredHoldsParams{TenantID: tid, Today: today})
}

func (PGStore) List(ctx context.Context, f StoreFilter, limit int) ([]Hold, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListHoldsParams{TenantID: tid, BySystem: f.BySystem, StudentIds: f.StudentIDs, RowLimit: int32(limit)}
	if f.Kind != nil {
		k := string(*f.Kind)
		p.Kind = &k
	}
	if f.Block != nil {
		b := string(*f.Block)
		p.Block = &b
	}
	rows, err := qs.ListHolds(ctx, p)
	return fromRows(rows), err
}

func one(r db.Hold, err error) (Hold, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrNotFound
	}
	if err != nil {
		return Hold{}, err
	}
	return fromRow(r), nil
}

func fromRows(rows []db.Hold) []Hold {
	out := make([]Hold, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out
}

func fromRow(r db.Hold) Hold {
	bs := make([]Block, 0, len(r.Blocks))
	for _, b := range r.Blocks {
		bs = append(bs, Block(b))
	}
	return Hold{ID: r.ID, StudentID: r.StudentID, Kind: Kind(r.Kind), Blocks: bs, SourceType: r.SourceType, SourceRef: r.SourceRef,
		Reason: r.Reason, Note: r.Note, PlacedBy: r.PlacedBy, LiftRoles: nonNil(r.LiftRoles), Status: Status(r.Status),
		PlacedAt: r.PlacedAt, Until: r.Until, LiftedAt: r.LiftedAt, LiftedBy: r.LiftedBy, LiftReason: r.LiftReason,
		Version: int(r.Version)}
}

func blockStrings(bs []Block) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, string(b))
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
