package admin

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"unisys/internal/foundation/roles"
	"unisys/internal/platform/actor"
	"unisys/web"
	c "unisys/web/components"
)

// Ending role assignments in bulk: a role's People and History tabs and the change history of
// every role. For whoever may assign roles (role.assign), each current assignment that isn't
// their own gets a tick box, and End role ends the ticked ones today with one optional reason,
// each through roles.Revoke as the End dialog does (never your own, never the last holder of a
// critical role: those are reported by person and role).

// endable: the caller (me) may try to end x from a table: it is still current and not theirs.
func endable(x roles.Holder, me uuid.UUID) bool {
	st := x.StateAt(nowFor())
	return x.UserID != me && (st == roles.StateActive || st == roles.StateScheduled)
}

// endBox is a row's tick-box value, "" when the row has none.
func endBox(b *c.BulkProps, x roles.Holder, me uuid.UUID) string {
	if b == nil || !endable(x, me) {
		return ""
	}
	return c.BulkValue(x.ID.String(), x.Version)
}

// endBoxLabel names a row's tick box: the person and the role.
func endBoxLabel(v web.View, x roles.Holder) string {
	return strconvReplace(v.T("web.table.select_row"), "{name}", holderName(v, x))
}

// holderName is how a bulk report names an assignment: person · role · where.
func holderName(v web.View, x roles.Holder) string {
	return x.Name() + " · " + v.T("role.name."+x.Role) + " · " + where(v, x)
}

// endBulk is the End role bar for rows (nil when the caller may not assign roles, or no row
// can be ended).
func endBulk(v web.View, t web.Table, form, action string, canAssign bool, me uuid.UUID, rows []roles.Holder) *c.BulkProps {
	if !canAssign || !slices.ContainsFunc(rows, func(x roles.Holder) bool { return endable(x, me) }) {
		return nil
	}
	return &c.BulkProps{Form: form, Action: action, Hidden: t.Bulk(v), Selected: v.T("web.table.selected"),
		ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{{
			Label: v.T("web.access.revoke.confirm"), Value: "revoke", Danger: true,
			Confirm: v.T("web.access.bulk.revoke_body"), Reason: v.T("web.access.reason"),
			Submit: v.T("web.access.bulk.revoke_submit")}}}
}

// callerID is who is signed in.
func callerID(ctx context.Context) uuid.UUID {
	a, _ := actor.From(ctx)
	return a.UserID
}

// bulkRole ends the assignments ticked on a role's People or History tab.
func (h *handlers) bulkRole(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if _, ok := roles.Lookup(key); !ok {
		http.NotFound(w, r)
		return
	}
	h.bulkEnd(w, r, "/admin/roles/"+key, roles.Filter{Role: key}, func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue("key", key)
		h.renderRole(w, r, http.StatusOK, "")
	})
}

// bulkHistory ends the assignments ticked on the change history.
func (h *handlers) bulkHistory(w http.ResponseWriter, r *http.Request) {
	h.bulkEnd(w, r, "/admin/roles/history", roles.Filter{Roles: roles.Keys()}, h.roleHistory)
}

// bulkEnd runs End role on each ticked assignment among those f lists, and shows the table
// (render) again with the report.
func (h *handlers) bulkEnd(w http.ResponseWriter, r *http.Request, path string, f roles.Filter, render http.HandlerFunc) {
	ctx := r.Context()
	v := web.NewView(r, "web.access.title")
	b := web.BulkOf(r, path)
	if b.Do != "revoke" {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	hs, err := h.d.Roles.Holders(ctx, f, maxHolders)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	names := make(map[uuid.UUID]string, len(hs))
	for _, x := range hs {
		names[x.ID] = holderName(v, x)
	}
	var run web.BulkRun
	for _, it := range b.Items {
		name, ok := names[it.ID]
		if !ok {
			continue // not an assignment of this table: ignored
		}
		_, err := h.d.Roles.Revoke(ctx, it.ID, it.Version, b.Reason)
		run.Add(name, bulkWhy(v, err))
	}
	report := run.Report(v, v.T(plural(run.OK, "web.access.bulk.ended_one", "web.access.bulk.ended")),
		v.T(plural(len(run.Failed), "web.access.bulk.failed_one", "web.access.bulk.failed")))
	render(w, web.Replay(w, r, b, report))
}
