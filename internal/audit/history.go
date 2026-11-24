package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/tenancy"
)

// Reading the log back for history pages. A module owns what its history means (which
// entities count), so it builds the Matches and checks who may read; this only reads.

// Match selects entries of one entity type: those whose entity id is in IDs or, when Field is
// set, those whose before or after record names one of IDs in that top-level field (a role
// assignment's ScopeID, an appointment's UnitID). Field names are Go field names, as the
// records were marshalled.
type Match struct {
	Type  string
	Field string
	IDs   []uuid.UUID
}

// Entry is one line of the log, with the names a page shows.
type Entry struct {
	ID         uuid.UUID
	At         time.Time
	Action     Action
	EntityType string
	EntityID   uuid.UUID
	ActorKind  string // user, system or job
	ActorName  string // "" when not a user, or the user has no person record
	Subject    string // the person the record names in its UserID field, if any (who was appointed)
	Reason     string
	Before     json.RawMessage
	After      json.RawMessage
}

// Cursor pages back: entries strictly older than this one.
type Cursor struct {
	At time.Time
	ID uuid.UUID
}

// Next is the cursor after the last entry of a page.
func (e Entry) Next() Cursor { return Cursor{At: e.At, ID: e.ID} }

var fieldName = func(f string) bool {
	if f == "" || len(f) > 40 {
		return false
	}
	for _, r := range f {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// History is what the log holds for the matches, newest first, at most limit entries. It must
// run inside database.ReadTx (the log is tenant data under RLS).
func History(ctx context.Context, matches []Match, before *Cursor, limit int) ([]Entry, error) {
	t, ok := tenancy.From(ctx)
	if !ok {
		return nil, database.ErrNoTenant
	}
	args := []any{t.ID}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	var or []string
	for _, m := range matches {
		if len(m.IDs) == 0 {
			continue
		}
		typ := arg(m.Type)
		if m.Field == "" {
			or = append(or, fmt.Sprintf("(a.entity_type = %s and a.entity_id = any(%s::uuid[]))", typ, arg(m.IDs)))
			continue
		}
		if !fieldName(m.Field) {
			return nil, fmt.Errorf("audit: bad field %q", m.Field)
		}
		// The field name is checked above and written as a literal: jsonb ->> takes text.
		or = append(or, fmt.Sprintf("(a.entity_type = %s and coalesce(a.after ->> '%s', a.before ->> '%s') = any(%s::text[]))",
			typ, m.Field, m.Field, arg(strs(m.IDs))))
	}
	if len(or) == 0 {
		return nil, nil
	}
	where := "a.tenant_id = $1 and (" + strings.Join(or, " or ") + ")"
	if before != nil {
		where += fmt.Sprintf(" and (a.occurred_at, a.id) < (%s, %s)", arg(before.At), arg(before.ID))
	}
	q := `select a.id, a.occurred_at, a.action, a.entity_type, a.entity_id, a.actor_kind,
	         coalesce(ap.given_names || ' ' || ap.family_name, ''),
	         coalesce(sp.given_names || ' ' || sp.family_name, ''),
	         coalesce(a.reason, ''), a.before, a.after
	  from audit_log a
	  left join users au on au.tenant_id = a.tenant_id and au.id = a.actor_id
	  left join persons ap on ap.tenant_id = au.tenant_id and ap.id = au.person_id
	  left join users su on su.tenant_id = a.tenant_id
	    and su.id::text = coalesce(a.after ->> 'UserID', a.before ->> 'UserID')
	  left join persons sp on sp.tenant_id = su.tenant_id and sp.id = su.person_id
	  where ` + where + `
	  order by a.occurred_at desc, a.id desc
	  limit ` + arg(limit)
	rows, err := database.Conn(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var action string
		var b, a []byte
		if err := rows.Scan(&e.ID, &e.At, &action, &e.EntityType, &e.EntityID, &e.ActorKind, &e.ActorName, &e.Subject,
			&e.Reason, &b, &a); err != nil {
			return nil, err
		}
		e.Action, e.Before, e.After = Action(action), b, a
		out = append(out, e)
	}
	return out, rows.Err()
}

func strs(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}
