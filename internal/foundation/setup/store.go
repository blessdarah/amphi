package setup

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/setup/db"
)

// PGStore keeps setup_progress (migration 00017). Must run inside database.Tx.
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Get(ctx context.Context, lock bool) (Progress, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Progress{}, err
	}
	q := db.New(database.Conn(ctx))
	if lock {
		if err := q.LockProgress(ctx, tid); err != nil {
			return Progress{}, err
		}
	}
	r, err := q.GetProgress(ctx, tid)
	if errors.Is(err, pgx.ErrNoRows) {
		return Progress{}, nil
	}
	if err != nil {
		return Progress{}, err
	}
	return Progress{Reached: int(r.Reached), FirstYear: r.FirstYear, EditorID: r.EditorID, EditorName: r.EditorName,
		EditorUntil: r.EditorUntil, FinishedAt: r.FinishedAt, Version: int(r.Version), UpdatedAt: &r.UpdatedAt,
		UpdatedBy: r.UpdatedBy, UpdatedByName: r.UpdatedByName}, nil
}

func (PGStore) Save(ctx context.Context, p Progress, oldVersion int) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	n, err := db.New(database.Conn(ctx)).SaveProgress(ctx, db.SaveProgressParams{TenantID: tid, Reached: int32(p.Reached),
		FirstYear: p.FirstYear, EditorID: p.EditorID, EditorUntil: p.EditorUntil, FinishedAt: p.FinishedAt,
		NewVersion: int32(p.Version), UpdatedAt: *p.UpdatedAt, UpdatedBy: p.UpdatedBy, OldVersion: int32(oldVersion)})
	return n == 1, err
}
