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

// Executor is what stores, audit and outbox run statements on: the current transaction,
// or the current batch (see Batch). It matches sqlc's DBTX.
type Executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Conn returns where statements go: the current batch if there is one, otherwise the
// current transaction. Panics outside Tx: that is a bug, not a runtime error.
func Conn(ctx context.Context) Executor {
	if b, ok := ctx.Value(batchKey{}).(*pgx.Batch); ok {
		return batchExec{b}
	}
	tx, ok := ctx.Value(txKey{}).(pgx.Tx)
	if !ok {
		panic("database.Conn called outside database.Tx")
	}
	return tx
}

// ---------- batches ----------

type batchKey struct{}

var (
	errBatchOutsideTx = errors.New("database: Batch called outside Tx")
	errNestedBatch    = errors.New("database: nested Batch is not allowed")
	// ErrReadInBatch: reads need their results straight away, so they can't be queued.
	// Read before the batch, or after it.
	ErrReadInBatch = errors.New("database: Query/QueryRow inside Batch")
)

// Batch runs fn with every Exec on Conn(ctx) queued instead of sent, then sends them all
// in one round trip inside the current transaction and checks each result in order. Use
// it for many independent writes, such as an import: stores, audit.Record and
// outbox.Publish need no changes. Inside fn, Exec always succeeds; a failure surfaces
// when fn returns, as a *BatchError naming the statement. The transaction then rolls
// back as usual, so a batch is all or nothing too.
func (db *DB) Batch(ctx context.Context, fn func(ctx context.Context) error) error {
	tx, ok := ctx.Value(txKey{}).(pgx.Tx)
	if !ok {
		return errBatchOutsideTx
	}
	if _, nested := ctx.Value(batchKey{}).(*pgx.Batch); nested {
		return errNestedBatch
	}
	b := &pgx.Batch{}
	if err := fn(context.WithValue(ctx, batchKey{}, b)); err != nil {
		return err
	}
	if b.Len() == 0 {
		return nil
	}
	br := tx.SendBatch(ctx, b)
	for i := range b.Len() {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return &BatchError{Index: i, Err: err}
		}
	}
	return br.Close()
}

// BatchError says which queued statement failed (0-based, in queue order).
type BatchError struct {
	Index int
	Err   error
}

func (e *BatchError) Error() string {
	return fmt.Sprintf("database: batch statement %d: %v", e.Index, e.Err)
}
func (e *BatchError) Unwrap() error { return e.Err }

// IsUniqueViolation reports whether err (from a statement or a batch) broke a unique constraint.
func IsUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

type batchExec struct{ b *pgx.Batch }

func (e batchExec) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	e.b.Queue(sql, args...)
	return pgconn.CommandTag{}, nil
}

func (batchExec) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, ErrReadInBatch }

func (batchExec) QueryRow(context.Context, string, ...any) pgx.Row { return errRow{} }

type errRow struct{}

func (errRow) Scan(...any) error { return ErrReadInBatch }

// TenantID returns the tenant of the current request or job; stores pass it to every query.
func TenantID(ctx context.Context) (uuid.UUID, error) {
	t, ok := tenancy.From(ctx)
	if !ok {
		return uuid.Nil, ErrNoTenant
	}
	return t.ID, nil
}
