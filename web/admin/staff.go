package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/staff"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Setup → Staff accounts (A-04, Paper P0-04): everyone who works in the system, the roles they
// hold, and their account's state. The system administrator invites, edits, suspends,
// reactivates and deactivates accounts (staff.manage); the Registrar, the Vice-Chancellor and
// the Director of HR read them (staff.read). Roles are given on the Scopes page's Assign drawer,
// which a person's Roles tab opens with them picked.

const staffPath = "/admin/staff"

// StaffPageSize is how many accounts the list reads per query; it reads on until it has them all.
// A variable so a test can make it small.
var StaffPageSize = 5000

type staffListPage struct {
	Table     web.Table
	Tab       string
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Rows      []acctRow
	Bulk      *c.BulkProps
	Report    *c.BulkReportProps
	CanManage bool
	Notice    string
	Invite    *staffForm // the Invite staff drawer
}

type acctRow struct {
	ID         uuid.UUID
	Version    int
	Name       string
	Initials   string
	Number     string
	Href       string
	Roles      []staffRole
	More       int // roles past the first three
	Status     string
	Tone       c.Tone
	LastSignIn string
	Invited    bool
}

type staffRole struct {
	Label string
	Head  bool // a head's role (Dean, HoD), drawn in cobalt
}

// staffForm is the invite drawer and the Profile tab's form.
type staffForm struct {
	GivenNames, FamilyName, StaffNumber string
	Contract, Email, Phone, Locale      string
	Version                             int
	Errs                                map[string]string
	Alert                               string
	Close                               string
	Back                                string
}

func (h *handlers) staffList(w http.ResponseWriter, r *http.Request) {
	h.renderStaffList(w, r, http.StatusOK, nil)
}

func (h *handlers) renderStaffList(w http.ResponseWriter, r *http.Request, status int, invite *staffForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.staff.title")
	if h.d.Staff == nil || !h.d.Staff.CanRead(ctx) {
		noAccess(w, r)
		return
	}
	t := listTable(r, staffPath, "invite", "done")
	p := staffListPage{Table: t, CanManage: h.d.Staff.CanManage(ctx), Report: web.BulkReportOf(r),
		Notice: staffNotice(v, r.URL.Query().Get("done"))}
	q := t.Get("q")
	// Every account matching the search, page by page (the list filters, counts and pages them
	// in memory, so it must have them all).
	var all []staff.Member
	for f := (staff.Filter{Query: q}); ; {
		page, err := h.d.Staff.List(ctx, f, StaffPageSize)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		all = append(all, page.Items...)
		if page.Next == nil {
			break
		}
		f.After = page.Next
	}
	held := h.heldRoles(ctx)
	now := h.d.Clock.Now()

	p.Tab = t.Get("status")
	if !slices.Contains([]string{"invited", "suspended", "deactivated"}, p.Tab) {
		p.Tab = ""
	}
	counts := map[string]int{}
	for _, m := range all {
		counts[string(m.Status)]++
	}
	role, contract := t.Get("role"), t.Get("contract")
	roleCounts, contractCounts := map[string]int{}, map[string]int{}
	var rows []acctRow
	for _, m := range all {
		if p.Tab != "" && string(m.Status) != p.Tab {
			continue
		}
		keys := map[string]bool{}
		for _, a := range held[m.UserID] {
			keys[a.Role] = true
		}
		if contract == "" || string(m.Contract) == contract {
			for k := range keys {
				roleCounts[k]++
			}
		}
		if role == "" || keys[role] {
			contractCounts[string(m.Contract)]++
		}
		if (role != "" && !keys[role]) || (contract != "" && string(m.Contract) != contract) {
			continue
		}
		rows = append(rows, acctRowOf(ctx, v, m, held[m.UserID], now))
	}
	total := len(all)
	p.Tabs = []c.Tab{
		{Label: v.T("web.staff.tab.all"), Href: t.Href("status", ""), Count: web.Number(v, total), Active: p.Tab == ""},
		{Label: v.T("web.staff.tab.invited"), Href: t.Href("status", "invited"), Count: web.Number(v, counts["invited"]), Active: p.Tab == "invited"},
		{Label: v.T("web.staff.tab.suspended"), Href: t.Href("status", "suspended"), Count: web.Number(v, counts["suspended"]), Active: p.Tab == "suspended"},
		{Label: v.T("web.staff.tab.deactivated"), Href: t.Href("status", "deactivated"), Count: web.Number(v, counts["deactivated"]), Active: p.Tab == "deactivated"},
	}
	p.Search = c.SearchProps{Action: t.Path, Value: q, Placeholder: v.T("web.staff.search"), Hidden: t.Keep("q")}
	roleF := web.Filter{Key: "role", Label: v.T("web.staff.filter.role")}
	for _, r := range roles.Catalogue {
		if n := roleCounts[r.Key]; n > 0 || role == r.Key {
			roleF.Options = append(roleF.Options, web.FilterValue{Value: r.Key, Label: v.T("role.name." + r.Key), Count: n})
		}
	}
	contractF := web.Filter{Key: "contract", Label: v.T("web.staff.filter.contract")}
	for _, k := range []staff.Contract{staff.ContractPermanent, staff.ContractPartTime, staff.ContractVisiting} {
		contractF.Options = append(contractF.Options, web.FilterValue{Value: string(k), Label: v.T("web.staff.contract." + string(k)),
			Count: contractCounts[string(k)]})
	}
	p.Rows = web.Slice(&t, rows)
	p.Table = t
	p.FilterBar = t.Filters(v, v.T(plural(len(rows), "web.staff.match_one", "web.staff.match")), len(rows), roleF, contractF)
	p.Pager = t.Pager(v, len(rows), len(p.Rows))
	if p.CanManage && len(p.Rows) > 0 {
		p.Bulk = &c.BulkProps{Form: "staff-bulk", Action: staffPath + "/bulk", Hidden: t.Bulk(v), Selected: v.T("web.table.selected"),
			ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{
				{Label: v.T("web.staff.resend"), Value: "resend"},
				{Label: v.T("web.staff.deactivate"), Value: "deactivate", Confirm: v.T("web.staff.bulk.deactivate_body"),
					Reason: v.T("web.table.reason"), Submit: v.T("web.staff.bulk.deactivate_submit"), Danger: true},
			}}
	}
	if invite != nil {
		p.Invite = invite
	} else if p.CanManage && r.URL.Query().Get("invite") == "1" {
		p.Invite = &staffForm{Contract: string(staff.ContractPermanent), Close: here(t), Back: here(t)}
	}
	web.Render(w, r, status, v, staffListView(v, h.shellFor(r, v, "staff"), p))
}

// heldRoles are everyone's current roles with their units, by person; empty when the caller
// can't read roles (the Director of HR reads accounts, not roles).
func (h *handlers) heldRoles(ctx context.Context) map[uuid.UUID][]roles.Holder {
	out := map[uuid.UUID][]roles.Holder{}
	if h.d.Roles == nil || !h.d.Roles.CanRead(ctx) {
		return out
	}
	hs, err := h.d.Roles.Holders(ctx, roles.Filter{State: "current", Roles: roles.Keys()}, 20000)
	if err != nil {
		return out
	}
	for _, x := range hs {
		out[x.UserID] = append(out[x.UserID], x)
	}
	return out
}

func acctRowOf(ctx context.Context, v web.View, m staff.Member, held []roles.Holder, now time.Time) acctRow {
	name := m.GivenNames + " " + m.FamilyName
	row := acctRow{ID: m.UserID, Version: m.Version, Name: name, Initials: initialsOf(name), Number: m.StaffNumber,
		Href: staffPath + "/" + m.UserID.String(), Invited: m.Status == staff.StatusInvited}
	row.Status, row.Tone = staffStatus(v, m, now)
	sort.SliceStable(held, func(i, j int) bool { return headRole(held[i].Role) && !headRole(held[j].Role) })
	for i, x := range held {
		if i == 3 {
			row.More = len(held) - 3
			break
		}
		row.Roles = append(row.Roles, staffRole{Label: roleWhere(v, x), Head: headRole(x.Role)})
	}
	if m.LastSignInAt != nil {
		row.LastSignIn = lastSeen(ctx, v, *m.LastSignInAt, now)
	} else {
		row.LastSignIn = v.T("web.staff.never")
	}
	return row
}

// headRole is a role that leads a unit, shown first and in cobalt.
func headRole(k string) bool {
	return k == "dean" || k == "hod" || k == "vice_chancellor" || k == "registrar" || k == "director_academic_affairs"
}

// roleWhere is "Lecturer · Mathematics": the role and the unit it is held in.
func roleWhere(v web.View, x roles.Holder) string {
	return join(" · ", v.T("role.name."+x.Role), x.UnitName(v.Locale))
}

// staffStatus is the account's state in words and its tone.
func staffStatus(v web.View, m staff.Member, now time.Time) (string, c.Tone) {
	switch {
	case m.InviteExpired(now):
		return v.T("web.staff.status.expired"), c.Warning
	case m.Status == staff.StatusInvited:
		return v.T("web.staff.status.invited"), c.Info
	case m.Status == staff.StatusActive:
		return v.T("web.staff.status.active"), c.Success
	case m.Status == staff.StatusSuspended:
		return v.T("web.staff.status.suspended"), c.Danger
	}
	return v.T("web.staff.status.deactivated"), c.Neutral
}

// lastSeen is "Today, 08:14", "Yesterday", "3 days ago" or "2 Sep".
func lastSeen(ctx context.Context, v web.View, at, now time.Time) string {
	local := dash.Now(ctx, fixedClock{at})
	days := dash.DaysLeft(dash.Today(local), dash.Today(dash.Now(ctx, fixedClock{now})))
	switch {
	case days <= 0:
		return v.T("web.audit.today") + ", " + local.Format("15:04")
	case days == 1:
		return v.T("web.audit.yesterday")
	case days < 7:
		return strings.ReplaceAll(v.T("web.staff.days_ago"), "{n}", strconv.Itoa(days))
	}
	return shortDate(v, local)
}

func staffNotice(v web.View, done string) string {
	switch done {
	case "invited", "invited_unsent", "updated", "suspended", "reactivated", "deactivated", "resent":
		return v.T("web.staff.done." + done)
	}
	return ""
}

// ---------- invite ----------

func (h *handlers) staffInvite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.staff.title")
	if h.d.Staff == nil {
		noAccess(w, r)
		return
	}
	f := staffFormOf(r)
	res, err := h.d.Staff.Invite(ctx, f.details())
	if err != nil {
		if denied(err) {
			noAccess(w, r)
			return
		}
		f.Errs = staffErrors(v.Locale, err)
		if len(f.Errs) == 0 {
			f.Alert = message(v.Locale, err)
		}
		back := f.Back
		if !strings.HasPrefix(back, staffPath) {
			back = staffPath
		}
		u, _ := url.Parse(back)
		f.Close, f.Back = back, back
		r2 := r.Clone(ctx)
		r2.URL = u
		w.Header().Set("HX-Replace-Url", back)
		h.renderStaffList(w, r2, http.StatusUnprocessableEntity, f)
		return
	}
	done := "invited"
	if !res.InviteSent {
		done = "invited_unsent"
	}
	http.Redirect(w, r, staffPath+"/"+res.Member.UserID.String()+"?tab=roles&done="+done, http.StatusSeeOther)
}

func staffFormOf(r *http.Request) *staffForm {
	_ = r.ParseForm()
	f := &staffForm{GivenNames: r.PostFormValue("givenNames"), FamilyName: r.PostFormValue("familyName"),
		StaffNumber: r.PostFormValue("staffNumber"), Contract: r.PostFormValue("contract"), Email: r.PostFormValue("email"),
		Phone: r.PostFormValue("phone"), Locale: r.PostFormValue("locale"), Back: r.PostFormValue("back")}
	f.Version, _ = strconv.Atoi(r.PostFormValue("version"))
	return f
}

func (f *staffForm) details() staff.Details {
	return staff.Details{GivenNames: f.GivenNames, FamilyName: f.FamilyName, StaffNumber: f.StaffNumber,
		Contract: staff.Contract(f.Contract), Email: f.Email, Phone: f.Phone, Locale: f.Locale}
}

// staffErrors are the form's errors by field (the email and staff number taken land on theirs).
func staffErrors(locale string, err error) map[string]string {
	var e *apperr.Error
	if errors.As(err, &e) {
		switch e.Code {
		case "staff.email_taken", "staff.login_taken":
			return map[string]string{"email": message(locale, err)}
		case "staff.staff_number_taken":
			return map[string]string{"staffNumber": message(locale, err)}
		}
	}
	return fieldErrors(locale, err)
}

// ---------- one person ----------

type staffRecordPage struct {
	M          staff.Member
	Name       string
	Initials   string
	Status     string
	Tone       c.Tone
	Tab        string
	Tabs       []c.Tab
	Notice     string
	Alert      string
	CanManage  bool
	CanAssign  bool
	CanRoles   bool
	CanAudit   bool
	Current    []staffAssignment
	Past       []staffAssignment
	AssignHref string
	Form       *staffForm
	Activity   []auditRow
	ActTotal   string // "312", or "10,000+" past the count's cap
	Dialog     string // suspend, reactivate, deactivate, resend
	Reason     string
	ReasonErr  string
	Ending     []string // the roles deactivation ends
	Self       bool
	Base       string
}

type staffAssignment struct {
	Role, Desc, Scope, Since, Until, By string
	Soon                                bool // ends within 90 days
	Acting                              bool
}

func (h *handlers) staffRecord(w http.ResponseWriter, r *http.Request) {
	h.renderStaffRecord(w, r, http.StatusOK, nil)
}

func (h *handlers) renderStaffRecord(w http.ResponseWriter, r *http.Request, status int, post *staffRecordPage) {
	ctx := r.Context()
	v := web.NewView(r, "web.staff.title")
	if h.d.Staff == nil || !h.d.Staff.CanRead(ctx) {
		noAccess(w, r)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	m, err := h.d.Staff.Get(ctx, id)
	if errors.Is(err, staff.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.problem(w, r, err)
		return
	}
	now := h.d.Clock.Now()
	base := staffPath + "/" + id.String()
	p := staffRecordPage{M: m, Name: m.GivenNames + " " + m.FamilyName, CanManage: h.d.Staff.CanManage(ctx), Base: base,
		Notice: staffNotice(v, r.URL.Query().Get("done"))}
	p.Initials = initialsOf(p.Name)
	p.Status, p.Tone = staffStatus(v, m, now)
	if a, ok := actor.From(ctx); ok && a.UserID == m.UserID {
		p.Self = true
	}
	p.CanRoles = h.d.Roles != nil && h.d.Roles.CanRead(ctx)
	p.CanAssign = p.CanRoles && h.d.Roles.CanAssign(ctx) && m.Status != staff.StatusDeactivated
	p.CanAudit = h.d.AuditLog != nil && h.d.AuditLog.CanRead(ctx)
	p.AssignHref = "/admin/scopes?" + url.Values{"assign": {"1"}, "user": {id.String()}}.Encode()

	p.Tab = r.URL.Query().Get("tab")
	if !slices.Contains([]string{"profile", "activity"}, p.Tab) {
		p.Tab = "roles"
	}
	if p.CanRoles {
		hs, err := h.d.Roles.Holders(ctx, roles.Filter{UserID: &id, Roles: roles.Keys()}, 500)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		for _, x := range hs {
			a := staffAssignment{Role: v.T("role.name." + x.Role), Desc: v.T("web.role.desc." + x.Role), Scope: x.UnitName(v.Locale),
				Since: admDate(v, dash.Now(ctx, fixedClock{x.ValidFrom})), By: x.GrantedByName, Acting: x.Acting}
			if a.Scope == "" {
				a.Scope = v.T("web.staff.whole_institution")
			}
			if x.ValidTo != nil {
				a.Until = admDate(v, dash.Now(ctx, fixedClock{*x.ValidTo}))
				a.Soon = x.ValidTo.Sub(now) < 90*24*time.Hour && x.ValidTo.After(now)
			}
			switch x.StateAt(now) {
			case roles.StateActive, roles.StateScheduled:
				p.Current = append(p.Current, a)
				p.Ending = append(p.Ending, join(" · ", a.Role, a.Scope))
			default:
				if x.RevokedAt != nil {
					a.Until = admDate(v, dash.Now(ctx, fixedClock{*x.RevokedAt}))
				}
				if len(p.Past) < 10 {
					p.Past = append(p.Past, a)
				}
			}
		}
	}
	p.Tabs = []c.Tab{
		{Label: v.T("web.staff.tab.profile"), Href: base + "?tab=profile", Active: p.Tab == "profile"},
		{Label: v.T("web.staff.tab.roles"), Href: base + "?tab=roles", Count: strconv.Itoa(len(p.Current)), Active: p.Tab == "roles"},
	}
	if p.CanAudit {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.staff.tab.activity"), Href: base + "?tab=activity", Active: p.Tab == "activity"})
	} else if p.Tab == "activity" {
		p.Tab = "roles"
	}
	if p.Tab == "profile" {
		p.Form = &staffForm{GivenNames: m.GivenNames, FamilyName: m.FamilyName, StaffNumber: m.StaffNumber, Contract: string(m.Contract),
			Email: m.Email, Phone: m.Phone, Locale: m.Locale, Version: m.Version, Back: base + "?tab=profile"}
	}
	if p.Tab == "activity" && p.CanAudit {
		page, err := h.d.AuditLog.ByActor(ctx, id, 0, 50)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		t := web.TableOf(&url.URL{Path: auditPath})
		for _, e := range page.Items {
			p.Activity = append(p.Activity, auditRowOf(ctx, v, t, e, now))
		}
		p.ActTotal = web.Number(v, page.Total)
		if page.Capped {
			p.ActTotal = auditCount(v, page.Total)
		}
	}
	if d := r.URL.Query().Get("dialog"); p.CanManage && !p.Self && staffDialogFits(d, m.Status) {
		p.Dialog = d
	}
	if post != nil {
		if post.Form != nil {
			p.Form, p.Tab = post.Form, "profile"
		}
		p.Dialog, p.Reason, p.ReasonErr, p.Alert = post.Dialog, post.Reason, post.ReasonErr, post.Alert
	}
	web.Render(w, r, status, v, staffRecordView(v, h.shellFor(r, v, "staff"), p))
}

// staffDialogFits is whether a status change's dialog applies to the account as it is.
func staffDialogFits(d string, s staff.Status) bool {
	switch d {
	case "resend":
		return s == staff.StatusInvited
	case "suspend":
		return s == staff.StatusActive
	case "reactivate":
		return s == staff.StatusSuspended || s == staff.StatusDeactivated
	case "deactivate":
		return s != staff.StatusDeactivated
	}
	return false
}

// staffUpdate saves the Profile tab.
func (h *handlers) staffUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.staff.title")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Staff == nil {
		http.NotFound(w, r)
		return
	}
	f := staffFormOf(r)
	ch := staff.Changes{GivenNames: &f.GivenNames, FamilyName: &f.FamilyName, StaffNumber: &f.StaffNumber, Email: &f.Email,
		Phone: &f.Phone, Locale: &f.Locale}
	contract := staff.Contract(f.Contract)
	ch.Contract = &contract
	if _, err := h.d.Staff.Update(ctx, id, f.Version, ch); err != nil {
		if denied(err) {
			noAccess(w, r)
			return
		}
		f.Errs = staffErrors(v.Locale, err)
		if len(f.Errs) == 0 {
			f.Alert = message(v.Locale, err)
		}
		r2 := r.Clone(ctx)
		r2.URL, _ = url.Parse(staffPath + "/" + id.String() + "?tab=profile")
		h.renderStaffRecord(w, r2, http.StatusUnprocessableEntity, &staffRecordPage{Form: f})
		return
	}
	http.Redirect(w, r, staffPath+"/"+id.String()+"?tab=profile&done=updated", http.StatusSeeOther)
}

// staffChange runs a status change from its dialog: resend, suspend, reactivate, deactivate.
func (h *handlers) staffChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.staff.title")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Staff == nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	do := r.PathValue("do")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	tab := r.PostFormValue("tab")
	if tab == "" {
		tab = "roles"
	}
	again := func(status int, p *staffRecordPage) {
		r2 := r.Clone(ctx)
		r2.URL, _ = url.Parse(staffPath + "/" + id.String() + "?tab=" + url.QueryEscape(tab))
		w.Header().Set("HX-Replace-Url", r2.URL.RequestURI())
		h.renderStaffRecord(w, r2, status, p)
	}
	if (do == "suspend" || do == "deactivate") && reason == "" {
		again(http.StatusUnprocessableEntity, &staffRecordPage{Dialog: do, ReasonErr: v.T("web.staff.reason_needed")})
		return
	}
	var done string
	switch do {
	case "resend":
		_, err = h.d.Staff.ResendInvite(ctx, id, version)
		done = "resent"
	case "suspend":
		_, err = h.d.Staff.Suspend(ctx, id, version, reason)
		done = "suspended"
	case "reactivate":
		_, err = h.d.Staff.Reactivate(ctx, id, version, reason)
		done = "reactivated"
	case "deactivate":
		_, err = h.d.Staff.Deactivate(ctx, id, version, reason)
		done = "deactivated"
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		if denied(err) {
			noAccess(w, r)
			return
		}
		again(http.StatusConflict, &staffRecordPage{Dialog: do, Reason: reason, Alert: message(v.Locale, err)})
		return
	}
	http.Redirect(w, r, staffPath+"/"+id.String()+"?tab="+url.QueryEscape(tab)+"&done="+done, http.StatusSeeOther)
}

// staffBulk resends invites or deactivates the ticked accounts, one at a time.
func (h *handlers) staffBulk(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.staff.title")
	b := web.BulkOf(r, staffPath)
	if h.d.Staff == nil || (b.Do != "resend" && b.Do != "deactivate") || len(b.Items) == 0 {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	var run web.BulkRun
	for _, it := range b.Items {
		name := it.ID.String()
		if m, err := h.d.Staff.Get(ctx, it.ID); err == nil {
			name = m.StaffNumber + " · " + m.GivenNames + " " + m.FamilyName
		}
		var err error
		switch {
		case b.Do == "deactivate" && b.Reason == "":
			run.Add(name, v.T("web.staff.reason_needed"))
			continue
		case b.Do == "deactivate":
			_, err = h.d.Staff.Deactivate(ctx, it.ID, it.Version, b.Reason)
		default:
			_, err = h.d.Staff.ResendInvite(ctx, it.ID, it.Version)
		}
		if err != nil {
			run.Add(name, message(v.Locale, err))
			continue
		}
		run.Add(name, "")
	}
	done := plural(run.OK, "web.staff.bulk.resent_one", "web.staff.bulk.resent")
	if b.Do == "deactivate" {
		done = plural(run.OK, "web.staff.bulk.deactivated_one", "web.staff.bulk.deactivated")
	}
	h.renderStaffList(w, web.Replay(w, r, b, run.Report(v, v.T(done),
		v.T(plural(len(run.Failed), "web.staff.bulk.failed_one", "web.staff.bulk.failed")))), http.StatusOK, nil)
}

// avatarToneOf picks an avatar colour from the name, so a person keeps theirs on every page.
func avatarToneOf(name string) string {
	tones := []string{"blue", "sun", "peach", "sage", "lilac", "teal", "rose", "stone"}
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	return tones[sum%len(tones)]
}
