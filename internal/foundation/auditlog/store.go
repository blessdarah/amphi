package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"unisys/internal/audit"
	"unisys/internal/database"
	"unisys/internal/tenancy"
)

// The log's queries. The filters are built here as SQL with numbered arguments; every value
// goes in as an argument, and the only literals are the sensitive prefixes and field names
// fixed in this package.

// sensitiveSQL is IsSensitive in SQL.
func sensitiveSQL() string {
	var or []string
	for _, p := range sensitive {
		if strings.HasSuffix(p, ".") {
			or = append(or, fmt.Sprintf("a.action like '%s%%'", p))
		} else {
			or = append(or, fmt.Sprintf("(a.action = '%s' or a.action like '%s.%%')", p, p))
		}
	}
	return "(" + strings.Join(or, " or ") + ")"
}

// CountCap is where the page stops counting; FacetSample is how many of the newest entries the
// filters' options are counted over; DeepSearchDays is the longest date range the search reads
// the records' values for (longer ranges search names, actions, reasons, ids and IPs only).
const (
	CountCap       = 10000
	FacetSample    = 50000
	DeepSearchDays = 92
)

const fromLog = ` from audit_log a
	  left join users au on au.tenant_id = a.tenant_id and au.id = a.actor_id
	  left join persons ap on ap.tenant_id = au.tenant_id and ap.id = au.person_id
	  where `

// countCapped counts the rows under a where clause up to CountCap.
func countCapped(ctx context.Context, where string, args []any) (int, bool, error) {
	return countUpTo(ctx, where, args, CountCap)
}

// countUpTo counts the rows under a where clause, stopping past limit: limit and true then.
func countUpTo(ctx context.Context, where string, args []any, limit int) (int, bool, error) {
	var n int
	err := database.Conn(ctx).QueryRow(ctx, `select count(*) from (select 1`+fromLog+where+
		fmt.Sprintf(` limit %d) x`, limit+1), args...).Scan(&n)
	if n > limit {
		return limit, true, err
	}
	return n, false, err
}

// sample is the newest FacetSample entries under a where clause, as s(action, actor_id, name).
func sample(where string) string {
	return `(select a.action, a.actor_id, coalesce(ap.given_names || ' ' || ap.family_name, '') as name` + fromLog + where +
		fmt.Sprintf(` order by a.occurred_at desc limit %d) s`, FacetSample)
}

// facetCounts counts the sample by an expression over s, busiest first.
func facetCounts(ctx context.Context, where string, args []any, expr string) ([]Option, error) {
	rows, err := database.Conn(ctx).Query(ctx, `select `+expr+`, count(*) from `+sample(where)+` group by 1 order by 2 desc, 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Option
	for rows.Next() {
		var o Option
		if err := rows.Scan(&o.Value, &o.Count); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// peopleCounts are the 40 busiest people in the sample.
func peopleCounts(ctx context.Context, where string, args []any) ([]Option, error) {
	rows, err := database.Conn(ctx).Query(ctx, `select s.actor_id, s.name, count(*) from `+sample(where)+`
	  where s.actor_id is not null group by 1, 2 order by 3 desc, 2 limit 40`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Option
	for rows.Next() {
		var id uuid.UUID
		var o Option
		if err := rows.Scan(&id, &o.Label, &o.Count); err != nil {
			return nil, err
		}
		o.Value = id.String()
		out = append(out, o)
	}
	return out, rows.Err()
}

// conditions is the where clause of a filter. The persons join (ap) must be in the query.
func conditions(ctx context.Context, f Filter) (string, []any, error) {
	t, ok := tenancy.From(ctx)
	if !ok {
		return "", nil, database.ErrNoTenant
	}
	args := []any{t.ID}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := []string{"a.tenant_id = $1"}
	switch f.View {
	case ViewSensitive:
		where = append(where, sensitiveSQL())
	case ViewExports:
		where = append(where, "a.action = 'audit.export'")
	}
	if f.Module != "" {
		ps := prefixes(f.Module)
		if f.Module == "other" {
			var all []string
			for p := range moduleOf {
				all = append(all, p)
			}
			where = append(where, "split_part(a.action, '.', 1) <> all("+arg(all)+"::text[])")
		} else {
			where = append(where, "split_part(a.action, '.', 1) = any("+arg(ps)+"::text[])")
		}
	}
	if f.Actor != nil {
		where = append(where, "a.actor_id = "+arg(*f.Actor))
	}
	if f.Verb != "" {
		where = append(where, "regexp_replace(a.action, '^.*\\.', '') = "+arg(f.Verb))
	}
	if f.From != nil {
		where = append(where, "a.occurred_at >= "+arg(*f.From))
	}
	if f.To != nil {
		where = append(where, "a.occurred_at < "+arg(*f.To))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		var or []string
		if id, err := uuid.Parse(q); err == nil {
			p := arg(id)
			or = append(or, "a.entity_id = "+p, "a.id = "+p, "a.actor_id = "+p)
		}
		if ValidIP(q) {
			or = append(or, "a.ip = "+arg(q)+"::inet")
		}
		like := arg("%" + escapeLike(q) + "%")
		or = append(or, "(ap.given_names || ' ' || ap.family_name) ilike "+like, "a.action ilike "+like, "a.reason ilike "+like)
		// The records' values are read only over a short range: across years that is a full scan.
		if f.From != nil && time.Since(*f.From) <= DeepSearchDays*24*time.Hour {
			or = append(or, "a.after::text ilike "+like, "a.before::text ilike "+like)
		}
		where = append(where, "("+strings.Join(or, " or ")+")")
	}
	return strings.Join(where, " and "), args, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// entries reads the log under a where clause (written against a, au, ap), newest first.
func entries(ctx context.Context, where string, args []any, offset, limit int) ([]Entry, error) {
	n := len(args)
	q := `select a.id, a.occurred_at, a.action, a.entity_type, a.entity_id, a.actor_kind, a.actor_id,
	         coalesce(ap.given_names || ' ' || ap.family_name, ''),
	         coalesce((select array_agg(distinct r.role order by r.role) from role_assignments r
	                   where r.tenant_id = a.tenant_id and r.user_id = a.actor_id and r.revoked_at is null
	                     and r.valid_from <= now() and (r.valid_to is null or r.valid_to > now())), '{}'),
	         coalesce(sp.given_names || ' ' || sp.family_name, ''),
	         coalesce(a.reason, ''), coalesce(host(a.ip), ''), coalesce(a.user_agent, ''), a.before, a.after
	  from audit_log a
	  left join users au on au.tenant_id = a.tenant_id and au.id = a.actor_id
	  left join persons ap on ap.tenant_id = au.tenant_id and ap.id = au.person_id
	  left join users su on su.tenant_id = a.tenant_id
	    and su.id::text = coalesce(a.after ->> 'UserID', a.before ->> 'UserID', a.after ->> 'userId', a.before ->> 'userId')
	  left join persons sp on sp.tenant_id = su.tenant_id and sp.id = su.person_id
	  where ` + where + `
	  order by a.occurred_at desc, a.id desc
	  offset $` + fmt.Sprint(n+1) + ` limit $` + fmt.Sprint(n+2)
	rows, err := database.Conn(ctx).Query(ctx, q, append(args, offset, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var action string
		var b, a []byte
		if err := rows.Scan(&e.ID, &e.At, &action, &e.EntityType, &e.EntityID, &e.ActorKind, &e.ActorID, &e.ActorName,
			&e.ActorRoles, &e.Subject, &e.Reason, &e.IP, &e.UserAgent, &b, &a); err != nil {
			return nil, err
		}
		e.Action, e.Before, e.After = audit.Action(action), json.RawMessage(b), json.RawMessage(a)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------- storage jobs (jobs.go) ----------

// line is an entry as the archive and the digests write it: fixed field order, times in UTC.
type line struct {
	ID         uuid.UUID       `json:"id"`
	OccurredAt string          `json:"occurred_at"`
	ActorID    *uuid.UUID      `json:"actor_id"`
	ActorKind  string          `json:"actor_kind"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   uuid.UUID       `json:"entity_id"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
	RequestID  string          `json:"request_id"`
	Reason     string          `json:"reason"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"user_agent"`
}

// eachEntry calls fn with each of the school's entries in [from, to), as canonical JSON lines,
// in (occurred_at, id) order. A month can be large, so the statement gets ten minutes.
func eachEntry(ctx context.Context, from, to time.Time, fn func([]byte) error) error {
	c := database.Conn(ctx)
	if _, err := c.Exec(ctx, `select set_config('statement_timeout', '600000', true)`); err != nil {
		return err
	}
	rows, err := c.Query(ctx, `select id, occurred_at, actor_id, actor_kind, action, entity_type, entity_id,
	       coalesce(before, 'null'::jsonb), coalesce(after, 'null'::jsonb), coalesce(request_id, ''), coalesce(reason, ''),
	       coalesce(host(ip), ''), coalesce(user_agent, '')
	  from audit_log where occurred_at >= $1 and occurred_at < $2
	  order by occurred_at, id`, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l line
		var at time.Time
		var b, a []byte
		if err := rows.Scan(&l.ID, &at, &l.ActorID, &l.ActorKind, &l.Action, &l.EntityType, &l.EntityID, &b, &a,
			&l.RequestID, &l.Reason, &l.IP, &l.UserAgent); err != nil {
			return err
		}
		l.OccurredAt, l.Before, l.After = at.UTC().Format(time.RFC3339Nano), b, a
		out, err := json.Marshal(l)
		if err != nil {
			return err
		}
		if err := fn(out); err != nil {
			return err
		}
	}
	return rows.Err()
}

func lastDigest(ctx context.Context) (Digest, error) {
	var d Digest
	err := database.Conn(ctx).QueryRow(ctx, `select day, entries, hash, prev_hash from audit_digests
	  order by day desc limit 1`).Scan(&d.Day, &d.Entries, &d.Hash, &d.PrevHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Digest{}, nil
	}
	return d, err
}

func firstEntryDay(ctx context.Context) (*time.Time, error) {
	var t *time.Time
	if err := database.Conn(ctx).QueryRow(ctx, `select min(occurred_at) from audit_log`).Scan(&t); err != nil || t == nil {
		return nil, err
	}
	d := utcDay(*t)
	return &d, nil
}

func insertDigest(ctx context.Context, d Digest) error {
	t, _ := tenancy.From(ctx)
	_, err := database.Conn(ctx).Exec(ctx, `insert into audit_digests (tenant_id, day, entries, hash, prev_hash)
	  values ($1, $2, $3, $4, $5)`, t.ID, d.Day, d.Entries, d.Hash, d.PrevHash)
	return err
}

// oldestOpenTx is when the oldest other open transaction of this role began; nil when none.
// Sessions of other roles show no times here, which is why Digest also waits DigestGrace.
func oldestOpenTx(ctx context.Context) (*time.Time, error) {
	var t *time.Time
	err := database.Conn(ctx).QueryRow(ctx, `select min(xact_start) from pg_stat_activity
	  where usename = current_user and pid <> pg_backend_pid() and xact_start is not null`).Scan(&t)
	return t, err
}

// digestBefore is the school's latest digest before day; nil when the chain starts on or after it.
func digestBefore(ctx context.Context, day time.Time) (*Digest, error) {
	var d Digest
	err := database.Conn(ctx).QueryRow(ctx, `select day, entries, hash, prev_hash from audit_digests
	  where day < $1 order by day desc limit 1`, day).Scan(&d.Day, &d.Entries, &d.Hash, &d.PrevHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// firstDigestDay is the first day of the school's chain; nil before any digest.
func firstDigestDay(ctx context.Context) (*time.Time, error) {
	var t *time.Time
	err := database.Conn(ctx).QueryRow(ctx, `select min(day) from audit_digests`).Scan(&t)
	return t, err
}

// entriesBetween counts the school's entries in [from, to).
func entriesBetween(ctx context.Context, from, to time.Time) (int, error) {
	var n int
	err := database.Conn(ctx).QueryRow(ctx, `select count(*) from audit_log where occurred_at >= $1 and occurred_at < $2`, from, to).Scan(&n)
	return n, err
}

// digestDays counts the school's digests in [from, to).
func digestDays(ctx context.Context, from, to time.Time) (int, error) {
	var n int
	err := database.Conn(ctx).QueryRow(ctx, `select count(*) from audit_digests where day >= $1 and day < $2`, from, to).Scan(&n)
	return n, err
}

func digests(ctx context.Context, from, to time.Time) ([]Digest, error) {
	rows, err := database.Conn(ctx).Query(ctx, `select day, entries, hash, prev_hash from audit_digests
	  where day >= $1 and day <= $2 order by day`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Digest
	for rows.Next() {
		var d Digest
		if err := rows.Scan(&d.Day, &d.Entries, &d.Hash, &d.PrevHash); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// monthsToArchive are the school's months before cutoff with entries and no archive yet.
func monthsToArchive(ctx context.Context, cutoff time.Time) ([]time.Time, error) {
	rows, err := database.Conn(ctx).Query(ctx, `select distinct date_trunc('month', occurred_at at time zone 'UTC') m
	  from audit_log where occurred_at < $1
	    and date_trunc('month', occurred_at at time zone 'UTC')::date not in (select month from audit_archives)
	  order by m`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var m time.Time
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, time.UTC))
	}
	return out, rows.Err()
}

func insertArchive(ctx context.Context, a Archived) error {
	t, _ := tenancy.From(ctx)
	_, err := database.Conn(ctx).Exec(ctx, `insert into audit_archives (tenant_id, month, object_key, sha256, entries, bytes)
	  values ($1, $2, $3, $4, $5, $6)`, t.ID, a.Month, a.Key, a.SHA256, a.Entries, a.Bytes)
	return err
}

func archives(ctx context.Context) ([]Archived, error) {
	rows, err := database.Conn(ctx).Query(ctx, `select month, object_key, sha256, entries, bytes, pruned_at
	  from audit_archives order by month`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Archived
	for rows.Next() {
		var a Archived
		if err := rows.Scan(&a.Month, &a.Key, &a.SHA256, &a.Entries, &a.Bytes, &a.PrunedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PoolPartitions calls audit_log_add_partitions on the app role's pool: a global function, so
// no school is needed. The function runs as the table's owner and can only add partitions.
type PoolPartitions struct{ Pool *pgxpool.Pool }

func (p PoolPartitions) AddPartitions(ctx context.Context, ahead int) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `select audit_log_add_partitions($1)`, ahead).Scan(&n)
	return n, err
}
