package module

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/module/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) State(ctx context.Context) (State, error) {
	r, err := db.New(database.Conn(ctx)).GetModules(ctx)
	if errors.Is(err, pgx.ErrNoRows) { // no tenant set
		return State{}, database.ErrNoTenant
	}
	if err != nil {
		return State{}, err
	}
	return State{Licensed: r.LicensedModules, Enabled: r.EnabledModules, Version: int(r.ModulesVersion)}, nil
}

func (PGStore) SetEnabled(ctx context.Context, code string, on bool) (int, error) {
	v, err := db.New(database.Conn(ctx)).SetEnabled(ctx, db.SetEnabledParams{Module: code, Enabled: on})
	return int(v), err
}

func (PGStore) Lock(ctx context.Context) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).LockModules(ctx, tid)
}
