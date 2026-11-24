package access

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/platform/actor"
	"unisys/internal/tenancy"
)

var superAdmin atomic.Bool

// EnableSuperAdmin makes the superadmin role count (RoleSuperAdmin). The server turns it on
// everywhere but production, at start-up.
func EnableSuperAdmin(on bool) { superAdmin.Store(on) }

// isSuperAdmin: one of the assignments is the superadmin role, and it counts here.
func isSuperAdmin(as []Assignment) bool {
	if !superAdmin.Load() {
		return false
	}
	for _, a := range as {
		if a.Role == RoleSuperAdmin && a.Scope == ScopeInstitution {
			return true
		}
	}
	return false
}

// Assignment is one active role_assignments row for the actor.
type Assignment struct {
	Role    Role
	Scope   ScopeType
	ScopeID *uuid.UUID
}

// PGAuthorizer loads the actor's active role assignments (once per request, see WithCache)
// and evaluates Policy + scope. Can must be called inside database.Tx.
type PGAuthorizer struct{}

func New() *PGAuthorizer { return &PGAuthorizer{} }

func (a *PGAuthorizer) Can(ctx context.Context, action Action, r Resource) (Decision, error) {
	grants, ok := Policy[action]
	if !ok {
		return Decision{Reason: "unknown_action"}, nil
	}
	act, ok := actor.From(ctx)
	if !ok {
		return Decision{Reason: "no_actor"}, nil
	}
	// System and job actors run use cases triggered by events and schedules, never by a request.
	if act.Kind == actor.KindSystem || act.Kind == actor.KindJob {
		return Decision{Allowed: true, Reason: "system"}, nil
	}
	as, err := assignments(ctx, act.UserID)
	if err != nil {
		return Decision{}, err
	}
	return Decide(ctx, grants, as, act, r, inOrgUnit)
}

// HasGrant reports whether the actor holds any role granted the action, whatever its scope. A
// list uses it to refuse outsiders, then checks each row's scope with Can. Call inside database.Tx.
func HasGrant(ctx context.Context, action Action) (bool, error) {
	act, ok := actor.From(ctx)
	if !ok {
		return false, nil
	}
	if act.Kind == actor.KindSystem || act.Kind == actor.KindJob {
		return true, nil
	}
	as, err := assignments(ctx, act.UserID)
	if err != nil {
		return false, err
	}
	if _, known := Policy[action]; known && isSuperAdmin(as) {
		return true, nil
	}
	for _, g := range Policy[action] {
		for _, a := range as {
			if a.Role == g.Role && a.Scope == g.Scope {
				return true, nil
			}
		}
	}
	return false, nil
}

// HasStaffGrant is HasGrant without the self and relationship grants: the actor holds a role that
// reads across records, so an empty list means "nothing in your scope", not "not for you".
func HasStaffGrant(ctx context.Context, action Action) (bool, error) {
	act, ok := actor.From(ctx)
	if !ok {
		return false, nil
	}
	if act.Kind == actor.KindSystem || act.Kind == actor.KindJob {
		return true, nil
	}
	as, err := assignments(ctx, act.UserID)
	if err != nil {
		return false, err
	}
	if _, known := Policy[action]; known && isSuperAdmin(as) {
		return true, nil
	}
	for _, g := range Policy[action] {
		if g.Scope == ScopeSelf || g.Scope == ScopeRelationship {
			continue
		}
		for _, a := range as {
			if a.Role == g.Role && a.Scope == g.Scope {
				return true, nil
			}
		}
	}
	return false, nil
}

// OrgCheck reports whether descendant sits under ancestor in the org tree.
type OrgCheck func(ctx context.Context, ancestor, descendant uuid.UUID) (bool, error)

// Decide is the pure policy evaluation: the first assignment whose role is granted the
// action and whose scope covers the resource allows it. Deny by default.
func Decide(ctx context.Context, grants []Grant, as []Assignment, act actor.Actor, r Resource, inOrg OrgCheck) (Decision, error) {
	if len(grants) > 0 && isSuperAdmin(as) {
		return Decision{Allowed: true, Reason: string(RoleSuperAdmin)}, nil
	}
	for _, g := range grants {
		for _, a := range as {
			if a.Role != g.Role || a.Scope != g.Scope {
				continue
			}
			ok, err := covers(ctx, a, act, r, inOrg)
			if err != nil {
				return Decision{}, err
			}
			if ok {
				return Decision{Allowed: true, Reason: string(g.Role) + "@" + string(g.Scope)}, nil
			}
		}
	}
	return Decision{Reason: "no_matching_role"}, nil
}

func covers(ctx context.Context, a Assignment, act actor.Actor, r Resource, inOrg OrgCheck) (bool, error) {
	switch a.Scope {
	case ScopeInstitution:
		return true, nil
	case ScopeSelf:
		return r.OwnerID != nil && *r.OwnerID == act.PersonID, nil
	case ScopeFaculty, ScopeDepartment:
		if a.ScopeID == nil || r.OrgUnit == nil {
			return false, nil
		}
		if *a.ScopeID == *r.OrgUnit {
			return true, nil
		}
		return inOrg(ctx, *a.ScopeID, *r.OrgUnit)
	default:
		// TODO: relationship (advisers, ADR-001) and office (cashiers) scopes. Deny until built.
		return false, nil
	}
}

// ---------- per-request cache ----------

type cacheKey struct{}

type cache struct {
	mu     sync.Mutex
	loaded bool
	as     []Assignment
}

// WithCache installs a per-request cache so role assignments are read once per request.
func WithCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, cacheKey{}, &cache{})
}

func assignments(ctx context.Context, userID uuid.UUID) ([]Assignment, error) {
	c, _ := ctx.Value(cacheKey{}).(*cache)
	if c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.loaded {
			return c.as, nil
		}
	}
	as, err := loadAssignments(ctx, userID)
	if err != nil {
		return nil, err
	}
	if c != nil {
		c.as, c.loaded = as, true
	}
	return as, nil
}

// loadAssignments reads the user's assignments that are in force now. "Now" is the api's
// clock, not the database's now(): assignments are stamped with the api's clock (granting
// "from now", revoking "now"), and a database whose clock runs a little behind (a Docker VM)
// would otherwise treat a role granted a moment ago as not started yet.
func loadAssignments(ctx context.Context, userID uuid.UUID) ([]Assignment, error) {
	t, ok := tenancy.From(ctx)
	if !ok {
		return nil, database.ErrNoTenant
	}
	rows, err := database.Conn(ctx).Query(ctx,
		`select role, scope_type, scope_id from role_assignments
		 where tenant_id = $1 and user_id = $2
		   and valid_from <= $3 and (valid_to is null or valid_to > $3)`, t.ID, userID, time.Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Assignment
	for rows.Next() {
		var a Assignment
		if err := rows.Scan(&a.Role, &a.Scope, &a.ScopeID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func inOrgUnit(ctx context.Context, ancestor, descendant uuid.UUID) (bool, error) {
	t, ok := tenancy.From(ctx)
	if !ok {
		return false, database.ErrNoTenant
	}
	var ok2 bool
	err := database.Conn(ctx).QueryRow(ctx,
		`select exists (select 1 from org_closure where tenant_id = $1 and ancestor_id = $2 and descendant_id = $3)`,
		t.ID, ancestor, descendant).Scan(&ok2)
	return ok2, err
}
