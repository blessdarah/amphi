package auditlog

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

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
		or = append(or, "(ap.given_names || ' ' || ap.family_name) ilike "+like,
			"a.action ilike "+like, "a.reason ilike "+like, "a.after::text ilike "+like, "a.before::text ilike "+like)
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
