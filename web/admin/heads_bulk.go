package admin

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/web"
	c "unisys/web/components"
)

// Head appointments in bulk: on the faculties table (Dean), the departments table and a
// faculty's departments (head of department), a row whose head waits for confirmation gets a
// tick box when the caller may act on that appointment: confirm or decline it (the VC for a
// Dean, the faculty's Dean for a head of department: the appointments to decide), or withdraw
// it (whoever may propose heads, the registrar). The tick box carries the appointment's id and
// version, not the unit's, and each one goes through the same service call as the dialog.

// headActs are the pending appointments the caller may act on, by id.
type headActs struct {
	Decide   map[uuid.UUID]roles.Appointment // confirm or decline
	Withdraw map[uuid.UUID]roles.Appointment
}

// maxPending is how many pending appointments a table looks at: every one a school has.
const maxPending = 1000

// headActsFor reads what the caller may do with the appointments waiting in s (nothing to read
// when none waits).
func (h *handlers) headActsFor(ctx context.Context, r rights, s orgunit.Structure) headActs {
	a := headActs{Decide: map[uuid.UUID]roles.Appointment{}, Withdraw: map[uuid.UUID]roles.Appointment{}}
	if !anyPending(s) {
		return a
	}
	if list, err := h.d.Roles.Appointments(ctx, roles.AppointmentFilter{ToDecide: true}, maxPending); err == nil {
		for _, x := range list {
			a.Decide[x.ID] = x
		}
	}
	if r.Propose {
		pending := roles.AppointmentPending
		if list, err := h.d.Roles.Appointments(ctx, roles.AppointmentFilter{Status: &pending}, maxPending); err == nil {
			for _, x := range list {
				a.Withdraw[x.ID] = x
			}
		}
	}
	return a
}

func anyPending(s orgunit.Structure) bool {
	for _, f := range s.Faculties {
		if f.Pending != nil {
			return true
		}
		for _, d := range f.Departments {
			if d.Pending != nil {
				return true
			}
		}
	}
	return false
}

// of is n's pending appointment when the caller may act on it.
func (a headActs) of(n orgunit.Node) (roles.Appointment, bool) {
	if n.Status != orgunit.StatusActive || n.Pending == nil || n.Pending.AppointmentID == nil {
		return roles.Appointment{}, false
	}
	if x, ok := a.Decide[*n.Pending.AppointmentID]; ok {
		return x, true
	}
	x, ok := a.Withdraw[*n.Pending.AppointmentID]
	return x, ok
}

// headBox is a row's tick-box value (the appointment's id and version), "" when it has none.
func headBox(a *headActs, n orgunit.Node) string {
	if a == nil {
		return ""
	}
	if x, ok := a.of(n); ok {
		return c.BulkValue(x.ID.String(), x.Version)
	}
	return ""
}

// headBoxLabel names a row's tick box: the person proposed and the unit.
func headBoxLabel(v web.View, n orgunit.Node) string {
	name := n.Name(v.Locale)
	if n.Pending != nil {
		name = n.Pending.Name + " · " + name
	}
	return strconvReplace(v.T("web.table.select_row"), "{name}", name)
}

// headBulk is the bar for the head appointments of rows (nil when the caller may act on none
// of them): Confirm and Decline for what's theirs to decide, Withdraw for what they may take back.
func headBulk(v web.View, t web.Table, form, action string, a headActs, rows []orgunit.Node) *c.BulkProps {
	var decide, withdraw bool
	for _, n := range rows {
		if n.Status != orgunit.StatusActive || n.Pending == nil || n.Pending.AppointmentID == nil {
			continue
		}
		_, d := a.Decide[*n.Pending.AppointmentID]
		_, w := a.Withdraw[*n.Pending.AppointmentID]
		decide, withdraw = decide || d, withdraw || w
	}
	if !decide && !withdraw {
		return nil
	}
	p := &c.BulkProps{Form: form, Action: action, Hidden: t.Bulk(v), Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection")}
	if decide {
		p.Actions = append(p.Actions,
			c.BulkAction{Label: v.T("web.structure.appointment.confirm"), Value: "confirm"},
			c.BulkAction{Label: v.T("web.structure.appointment.decline"), Value: "decline", Danger: true,
				Confirm: v.T("web.structure.bulk.decline_body"), Reason: v.T("web.structure.appointment.decline_reason"),
				Submit: v.T("web.structure.bulk.decline_submit")})
	}
	if withdraw {
		p.Actions = append(p.Actions, c.BulkAction{Label: v.T("web.structure.appointment.withdraw"), Value: "withdraw", Danger: true,
			Confirm: v.T("web.structure.bulk.withdraw_body"), Submit: v.T("web.structure.bulk.withdraw_submit")})
	}
	return p
}

// isHeadAction: the bulk action is on head appointments.
func isHeadAction(do string) bool { return do == "confirm" || do == "decline" || do == "withdraw" }

// runHeads confirms, declines or withdraws the ticked appointments of units (the table's), each
// with the dialog's own service call, and reports by unit code and person. Ids that aren't a
// pending appointment of units are ignored.
func (h *handlers) runHeads(ctx context.Context, v web.View, b web.Bulk, units []orgunit.Node) c.BulkReportProps {
	names := map[uuid.UUID]string{}
	for _, n := range units {
		if n.Pending != nil && n.Pending.AppointmentID != nil {
			names[*n.Pending.AppointmentID] = n.Code + " · " + n.Pending.Name
		}
	}
	var run web.BulkRun
	for _, it := range b.Items {
		name, ok := names[it.ID]
		if !ok {
			continue
		}
		var err error
		switch {
		case b.Do == "confirm":
			_, err = h.d.Roles.ConfirmHead(ctx, it.ID, it.Version)
		case b.Do == "withdraw":
			_, err = h.d.Roles.WithdrawHead(ctx, it.ID, it.Version)
		case b.Reason == "":
			err = errReasonRequired
		default:
			_, err = h.d.Roles.DeclineHead(ctx, it.ID, it.Version, b.Reason)
		}
		run.Add(name, bulkWhy(v, err))
	}
	done := map[string]string{"confirm": "confirmed", "decline": "declined", "withdraw": "withdrawn"}[b.Do]
	return run.Report(v, v.T(plural(run.OK, "web.structure.bulk."+done+"_one", "web.structure.bulk."+done)),
		v.T(plural(len(run.Failed), "web.structure.bulk.failed_one", "web.structure.bulk.failed")))
}

// allUnits is every faculty and department of s.
func allUnits(s orgunit.Structure) []orgunit.Node {
	var out []orgunit.Node
	for _, f := range s.Faculties {
		out = append(out, f)
		out = append(out, f.Departments...)
	}
	return out
}

// bulkDepartments acts on the head appointments ticked on a faculty's departments table, and
// shows the table again with the report.
func (h *handlers) bulkDepartments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	b := web.BulkOf(r, "/admin/structure/"+id.String())
	if !isHeadAction(b.Do) {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	f, ok := s.Find(id)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	report := h.runHeads(ctx, v, b, f.Departments)
	rr := web.Replay(w, r, b, report)
	rr.SetPathValue("id", id.String())
	h.renderFaculty(w, rr, http.StatusOK, nil)
}
