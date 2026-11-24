package hold

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/finance/hold/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) ListActive(ctx context.Context, studentID uuid.UUID) ([]Hold, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListActiveHolds(ctx, db.ListActiveHoldsParams{TenantID: tid, StudentID: studentID})
	if err != nil {
		return nil, err
	}
	out := make([]Hold, 0, len(rows))
	for _, r := range rows {
		out = append(out, Hold{ID: r.ID, StudentID: r.StudentID, Kind: Kind(r.Kind), SourceType: r.SourceType,
			SourceRef: r.SourceRef, Status: Status(r.Status), PlacedAt: r.PlacedAt, LiftedAt: r.LiftedAt})
	}
	return out, nil
}

func (PGStore) ActiveFromInvoice(ctx context.Context, studentID, invoiceID uuid.UUID) ([]Hold, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListActiveFromSource(ctx, db.ListActiveFromSourceParams{TenantID: tid,
		StudentID: studentID, SourcePrefix: invoiceID.String()})
	if err != nil {
		return nil, err
	}
	out := make([]Hold, 0, len(rows))
	for _, r := range rows {
		out = append(out, Hold{ID: r.ID, StudentID: r.StudentID, Kind: Kind(r.Kind), SourceType: r.SourceType,
			SourceRef: r.SourceRef, Status: Status(r.Status), PlacedAt: r.PlacedAt, LiftedAt: r.LiftedAt})
	}
	return out, nil
}

func (PGStore) Lift(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	n, err := db.New(database.Conn(ctx)).LiftHold(ctx, db.LiftHoldParams{TenantID: tid, ID: id, LiftedAt: &at})
	return n == 1, err
}
