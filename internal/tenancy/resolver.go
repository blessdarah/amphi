package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGResolver reads the global tenant tables through the tenant_lookup view, with a TTL cache.
// TODO: invalidate on change via LISTEN/NOTIFY (open point in the LLD).
type PGResolver struct {
	pool   *pgxpool.Pool
	ttl    time.Duration
	mu     sync.RWMutex
	byHost map[string]cached
	byID   map[uuid.UUID]cached
}

type cached struct {
	t   Tenant
	err error
	at  time.Time
}

func NewResolver(pool *pgxpool.Pool, ttl time.Duration) *PGResolver {
	return &PGResolver{pool: pool, ttl: ttl, byHost: map[string]cached{}, byID: map[uuid.UUID]cached{}}
}

func (r *PGResolver) ByHost(ctx context.Context, host string) (Tenant, error) {
	host = normaliseHost(host)
	r.mu.RLock()
	c, ok := r.byHost[host]
	r.mu.RUnlock()
	if ok && time.Since(c.at) < r.ttl {
		return c.t, c.err
	}
	t, err := r.load(ctx, host)
	if err != nil && !errors.Is(err, ErrUnknownTenant) {
		return Tenant{}, err // don't cache infrastructure errors
	}
	r.mu.Lock()
	r.byHost[host] = cached{t: t, err: err, at: time.Now()}
	r.mu.Unlock()
	return t, err
}

// Forget drops every cached host of this tenant, so the next request reloads it (after a
// status change such as going live). It only clears this instance's cache: other instances
// still serve their cached entry until it expires (the TTL, 60 s in internal/server/infra.go).
func (r *PGResolver) Forget(tenantID uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for host, c := range r.byHost {
		if c.t.ID == tenantID {
			delete(r.byHost, host)
		}
	}
	delete(r.byID, tenantID)
}

// ByID loads a school by its id, for work that doesn't come from a request (the outbox
// dispatcher). Same cache lifetime as ByHost.
func (r *PGResolver) ByID(ctx context.Context, id uuid.UUID) (Tenant, error) {
	r.mu.RLock()
	c, ok := r.byID[id]
	r.mu.RUnlock()
	if ok && time.Since(c.at) < r.ttl {
		return c.t, c.err
	}
	var t Tenant
	var tz string
	err := r.pool.QueryRow(ctx,
		`select id, slug, default_locale, time_zone, status, enabled_modules from tenants where id = $1`, id).
		Scan(&t.ID, &t.Slug, &t.Locale, &tz, &t.Status, &t.Modules)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrUnknownTenant // not cached: it may be being provisioned
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("tenancy: load %s: %w", id, err)
	}
	if t.TimeZone, err = time.LoadLocation(tz); err != nil {
		return Tenant{}, fmt.Errorf("tenancy: tenant %s time zone %q: %w", t.Slug, tz, err)
	}
	r.mu.Lock()
	r.byID[id] = cached{t: t, at: time.Now()}
	r.mu.Unlock()
	return t, nil
}

func (r *PGResolver) load(ctx context.Context, host string) (Tenant, error) {
	var t Tenant
	var tz string
	err := r.pool.QueryRow(ctx,
		`select id, slug, default_locale, time_zone, status, modules from tenant_lookup where domain = $1`, host).
		Scan(&t.ID, &t.Slug, &t.Locale, &tz, &t.Status, &t.Modules)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrUnknownTenant
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("tenancy: lookup %q: %w", host, err)
	}
	if t.TimeZone, err = time.LoadLocation(tz); err != nil {
		return Tenant{}, fmt.Errorf("tenancy: tenant %s time zone %q: %w", t.Slug, tz, err)
	}
	return t, nil
}

func normaliseHost(h string) string {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if i := strings.LastIndexByte(h, ':'); i > 0 && !strings.Contains(h[i:], "]") {
		h = h[:i]
	}
	return h
}
