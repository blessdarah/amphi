// Package database owns the Postgres pools and the one way to run a use case:
// Tx / ReadTx, which set app.tenant_id and app.actor_id for RLS and audit
// (ADR-002, LLD Platform §2).
package database

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"unisys/internal/platform/actor"
	"unisys/internal/platform/config"
	"unisys/internal/tenancy"
)

type DB struct {
	pool             *pgxpool.Pool // unisys_app
	platform         *pgxpool.Pool // unisys_platform (may equal pool in local dev)
	statementTimeout time.Duration
}

// Open creates the pools. Connections are lazy; StartupChecks pings.
func Open(ctx context.Context, cfg config.DBConfig) (*DB, error) {
	app, err := newPool(ctx, cfg.URL, cfg.MaxConns)
	if err != nil {
		return nil, fmt.Errorf("database: app pool: %w", err)
	}
	db := &DB{pool: app, platform: app, statementTimeout: cfg.StatementTimeout}
	if cfg.PlatformURL != "" {
		if db.platform, err = newPool(ctx, cfg.PlatformURL, 4); err != nil {
			app.Close()
			return nil, fmt.Errorf("database: platform pool: %w", err)
		}
	}
	return db, nil
}

func newPool(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	pc.MaxConns = maxConns
	return pgxpool.NewWithConfig(ctx, pc)
}

func (db *DB) Close() error {
	if db.platform != db.pool {
		db.platform.Close()
	}
	db.pool.Close()
	return nil
}

// Pool is the app-role pool, for start-up checks and the job runner only.
func (db *DB) Pool() *pgxpool.Pool { return db.pool }

// Platform is the unisys_platform pool: tenant lookup and cross-tenant dispatcher reads.
func (db *DB) Platform() *pgxpool.Pool { return db.platform }

func (db *DB) Ping(ctx context.Context) error { return db.pool.Ping(ctx) }

// Tx runs fn in one transaction with the tenant and actor set for RLS and audit.
// Every use case uses it, even read-only ones (RLS needs app.tenant_id).
func (db *DB) Tx(ctx context.Context, fn func(ctx context.Context) error) error {
	return db.run(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, fn)
}

// ReadTx is a READ ONLY transaction for queries. REPEATABLE READ gives every statement
// in it the same snapshot, so a view built from several queries (an invoice and its
// holds, say) never mixes data from before and after a concurrent commit. Read-only
// transactions take no locks and never block writers at this level.
func (db *DB) ReadTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return db.run(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, fn)
}

var ErrNoTenant = errors.New("database: no tenant in context")
var errNested = errors.New("database: nested Tx is not allowed")

const maxAttempts = 3

func (db *DB) run(ctx context.Context, opts pgx.TxOptions, fn func(context.Context) error) error {
	t, ok := tenancy.From(ctx)
	if !ok {
		return ErrNoTenant // fail closed, run no query
	}
	if _, nested := ctx.Value(txKey{}).(pgx.Tx); nested {
		return errNested
	}
	a, _ := actor.From(ctx)
	actorID := ""
	if a.Kind == actor.KindUser {
		actorID = a.UserID.String()
	}
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err = pgx.BeginTxFunc(ctx, db.pool, opts, func(tx pgx.Tx) error {
			// SET LOCAL can't take parameters; set_config(..., true) is the parameterised equivalent.
			if _, err := tx.Exec(ctx,
				`select set_config('app.tenant_id', $1, true), set_config('app.actor_id', $2, true),
				        set_config('statement_timeout', $3, true)`,
				t.ID.String(), actorID, fmt.Sprint(db.statementTimeout.Milliseconds())); err != nil {
				return err
			}
			return fn(context.WithValue(ctx, txKey{}, tx))
		})
		if !retryable(err) || attempt == maxAttempts {
			return err
		}
		time.Sleep(time.Duration(attempt*20+rand.IntN(30)) * time.Millisecond)
	}
	return err
}

// retryable: only serialization failures and deadlocks, never anything else.
func retryable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "40001" || pe.Code == "40P01")
}

type txKey struct{}

// Conn returns the current transaction from ctx. Panics outside Tx: that is a bug, not a runtime error.
func Conn(ctx context.Context) pgx.Tx {
	tx, ok := ctx.Value(txKey{}).(pgx.Tx)
	if !ok {
		panic("database.Conn called outside database.Tx")
	}
	return tx
}

// TenantID returns the tenant of the current request or job; stores pass it to every query.
func TenantID(ctx context.Context) (uuid.UUID, error) {
	t, ok := tenancy.From(ctx)
	if !ok {
		return uuid.Nil, ErrNoTenant
	}
	return t.ID, nil
}
