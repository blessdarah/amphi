// Package audit writes the append-only audit log for E/A/P actions, in the same
// transaction as the change (LLD Access §3). The app role has INSERT/SELECT only.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/httpx"
	"unisys/internal/platform/ids"
	"unisys/internal/tenancy"
)

// Viewer is implemented by aggregates: the audit view excludes restricted fields.
type Viewer interface{ AuditView() any }

// Action names what happened, as written to audit_log.action: <entity>.<verb>, e.g.
// orgunit.approve, role.head.confirm. Each package declares its own (audit.go there). They
// are not permissions: one access.Action (orgunit.manage) covers several of them
// (orgunit.create, orgunit.edit, orgunit.archive …), and some exist only here.
type Action string

// Record must be called inside database.Tx.
func Record(ctx context.Context, action Action, entityType string, entityID uuid.UUID, before, after any, reason string) error {
	t, ok := tenancy.From(ctx)
	if !ok {
		return database.ErrNoTenant
	}
	a, _ := actor.From(ctx)
	kind := a.Kind
	if kind == "" {
		kind = actor.KindSystem
	}
	var actorID *uuid.UUID
	if kind == actor.KindUser {
		actorID = &a.UserID
	}
	b, err := view(before)
	if err != nil {
		return err
	}
	af, err := view(after)
	if err != nil {
		return err
	}
	client := httpx.ClientFrom(ctx)
	_, err = database.Conn(ctx).Exec(ctx,
		`insert into audit_log (id, tenant_id, actor_id, actor_kind, action, entity_type, entity_id, before, after, request_id, reason,
		                        ip, user_agent)
		 values ($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,''),nullif($11,''),nullif($12,'')::inet,nullif($13,''))`,
		ids.New(), t.ID, actorID, kind, string(action), entityType, entityID, b, af, httpx.RequestIDFrom(ctx), reason,
		client.IP, client.UserAgent)
	return err
}

func view(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	if av, ok := v.(Viewer); ok {
		v = av.AuditView()
	}
	return json.Marshal(v)
}
