package admin

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/auditlog"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Setup → Audit log (A-24, Paper P6-24): every change in the system, who made it and from
// where, read-only. Tabs All · Sensitive · Exports, search, filters (period, module, person,
// action type), a drawer with what changed, and an export that needs a reason and is itself
// logged. Only the system administrator and the Registrar may read it (audit.read); others get
// the locked state that points them at a record's History tab.

const auditPath = "/admin/audit"

// auditPeriods are the Date filter's values; the default is the last 7 days.
var auditPeriods = []string{"today", "7d", "30d", "year", "all"}

type auditPage struct {
	Table     web.Table
	Tab       string
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Rows      []auditRow
	Total     int
	Foot      string // "1,284 entries in 7 days · times in WAT"
	Archived  string // "Entries before March 2025 are in the archive." when months have left the database
	CanExport bool
	Entry     *auditEntry  // the drawer
	Export    *auditExport // the export dialog
}

// auditRow is one line of the table.
type auditRow struct {
	ID        uuid.UUID
	Day, Time string // "Today", "10:02"
	Who, Role string
	Action    string
	Sensitive bool
	Code, Sub string
	Module    string
	IP        string
	Device    string
	Open      string // the drawer's link
}

// auditEntry is the drawer.
type auditEntry struct {
	ID         uuid.UUID // the open row is highlighted by id, not by Ref
	Title, Ref string
	Sensitive  bool
	When       string
	Who        string
	As         string
	Record     string
	RecordHref string
	Client     string // "41.202.219.14 · Chrome · Windows"
	Changes    []auditlog.Field
	Reason     string
	Related    []auditRelated
	Close      string
	Prev, Next string
}

type auditRelated struct {
	Label, When string
	Href        string
	Done        bool
}

// auditExport is the export dialog.
type auditExport struct {
	Count      string
	Period     string
	Scope      string // "All modules · all people · all actions" or the filters' chips
	Close      string
	Back       string
	Hidden     map[string]string
	Reason     string
	ReasonErr  string
	Values, IP bool
	Alert      string
	Over       bool // more than the export limit: no Export button
}

func (h *handlers) auditList(w http.ResponseWriter, r *http.Request) {
	h.renderAudit(w, r, http.StatusOK, nil)
}

func (h *handlers) renderAudit(w http.ResponseWriter, r *http.Request, status int, export *auditExport) {
	ctx := r.Context()
	v := web.NewView(r, "web.audit.title")
	if h.d.AuditLog == nil || !h.d.AuditLog.CanRead(ctx) {
		web.Render(w, r, http.StatusForbidden, v, auditLocked(v, h.shellFor(r, v, "audit")))
		return
	}
	t := listTable(r, auditPath, "entry", "export")
	f, period := auditFilter(ctx, h, t)
	p := auditPage{Table: t, Tab: string(f.View), CanExport: h.d.AuditLog.CanExport(ctx)}
	// One row more than the page: whether a next page exists, even past the count's cap.
	page, err := h.d.AuditLog.List(ctx, f, t.Offset(), t.Size+1)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if !page.Capped && t.Offset() >= page.Total && page.Total > 0 {
		fitPage(&t, page.Total)
		if page, err = h.d.AuditLog.List(ctx, f, t.Offset(), t.Size+1); err != nil {
			h.problem(w, r, err)
			return
		}
	}
	more := len(page.Items) > t.Size
	if more {
		page.Items = page.Items[:t.Size]
	}
	p.Table, p.Total = t, page.Total
	counts, err := h.d.AuditLog.Counts(ctx, f)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	facets, err := h.d.AuditLog.Facets(ctx, f)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	now := h.d.Clock.Now()
	for _, e := range page.Items {
		p.Rows = append(p.Rows, auditRowOf(ctx, v, t, e, now))
	}
	p.Tabs = []c.Tab{
		{Label: v.T("web.audit.tab.all"), Href: t.Href("view", ""), Count: auditCount(v, counts.All), Active: p.Tab == ""},
		{Label: v.T("web.audit.tab.sensitive"), Href: t.Href("view", "sensitive"), Count: auditCount(v, counts.Sensitive),
			Tone: c.Danger, Active: p.Tab == "sensitive"},
		{Label: v.T("web.audit.tab.exports"), Href: t.Href("view", "exports"), Count: auditCount(v, counts.Exports), Active: p.Tab == "exports"},
	}
	if counts.Sensitive == 0 {
		p.Tabs[1].Tone = ""
	}
	p.Search = c.SearchProps{Action: t.Path, Value: f.Query, Placeholder: v.T("web.audit.search"), Hidden: t.Keep("q")}
	match := v.T(plural(page.Total, "web.audit.match_one", "web.audit.match"))
	if page.Capped {
		match = strings.ReplaceAll(v.T("web.audit.match_capped"), "{cap}", web.Number(v, auditlog.CountCap))
	}
	// The Date filter is always applied: with none chosen it is the last 7 days, shown as a chip
	// like a chosen one. Its × switches between that default and All time.
	dated := t
	if dated.Get("period") == "" {
		dated.Query = cloneValues(t.Query)
		dated.Query.Set("period", period)
	}
	p.FilterBar = dated.Filters(v, match, page.Total,
		auditFilters(v, period, facets)...)
	dateIs := strings.ReplaceAll(v.T("web.table.is"), "{field}", v.T("web.audit.filter.date"))
	for i, ch := range p.FilterBar.Chips {
		if ch.Field != dateIs {
			continue
		}
		if period == "all" {
			p.FilterBar.Chips[i].Remove = t.Href("period", "")
		} else {
			p.FilterBar.Chips[i].Remove = t.Href("period", "all")
		}
	}
	p.Pager = t.Pager(v, page.Total, len(p.Rows))
	if page.Capped {
		// Past the cap the total isn't known: "10,001–10,025 of 10,000+", and Next while rows remain.
		from, to := t.Offset()+1, t.Offset()+len(p.Rows)
		if len(p.Rows) == 0 {
			from = 0
		}
		p.Pager.Range = strings.NewReplacer("{from}", web.Number(v, from), "{to}", web.Number(v, to),
			"{total}", auditCount(v, page.Total)).Replace(v.T("web.table.range"))
		p.Pager.Next = ""
		if more {
			p.Pager.Next = t.Href("page", strconv.Itoa(t.Page+1))
		}
	}
	if period == "all" || period == "year" {
		if as, err := h.d.AuditLog.Archives(ctx); err == nil {
			var pruned []time.Time
			for _, a := range as {
				if a.PrunedAt != nil {
					pruned = append(pruned, a.Month)
				}
			}
			if len(pruned) > 0 {
				p.Archived = strings.ReplaceAll(v.T("web.audit.archived"), "{months}", monthRuns(v, pruned))
			}
		}
	}
	p.Foot = strings.NewReplacer("{period}", v.T("web.audit.period_in."+period), "{zone}", zoneName(ctx, now)).
		Replace(v.T("web.audit.foot"))

	if id, err := uuid.Parse(r.URL.Query().Get("entry")); err == nil {
		e, err := h.d.AuditLog.Get(ctx, id)
		if err != nil && !errors.Is(err, auditlog.ErrNotFound) {
			h.problem(w, r, err)
			return
		}
		if err == nil {
			p.Entry = h.auditDrawer(ctx, v, t, e, p.Rows)
		}
	}
	if export != nil {
		p.Export = export
	} else if r.URL.Query().Get("export") == "1" && p.CanExport {
		n, over, err := h.d.AuditLog.ExportCount(ctx, f)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		p.Export = auditExportOf(v, t, period, n, over, p.FilterBar)
	}
	web.Render(w, r, status, v, auditView(v, h.shellFor(r, v, "audit"), p))
}

// auditFilter reads the page's query into a filter; period is the Date filter's value.
func auditFilter(ctx context.Context, h *handlers, t web.Table) (auditlog.Filter, string) {
	f := auditlog.Filter{Query: t.Get("q"), Module: t.Get("module"), Verb: t.Get("verb")}
	switch t.Get("view") {
	case "sensitive":
		f.View = auditlog.ViewSensitive
	case "exports":
		f.View = auditlog.ViewExports
	}
	if !slices.Contains(auditlog.Modules, f.Module) {
		f.Module = ""
	}
	if len(f.Verb) > 40 {
		f.Verb = ""
	}
	f.Actor = idParam(t, "by")
	period := t.Get("period")
	if !slices.Contains(auditPeriods, period) {
		period = "7d"
	}
	today := dash.Today(dash.Now(ctx, h.d.Clock))
	var from time.Time
	switch period {
	case "today":
		from = today
	case "7d":
		from = today.AddDate(0, 0, -6)
	case "30d":
		from = today.AddDate(0, 0, -29)
	case "year":
		from = time.Date(today.Year(), 1, 1, 0, 0, 0, 0, today.Location())
	}
	if !from.IsZero() {
		f.From = &from
	}
	return f, period
}

// auditFilters are the page's filters: Date (always applied), Module, Person, Action type.
func auditFilters(v web.View, period string, fc auditlog.Facets) []web.Filter {
	date := web.Filter{Key: "period", Label: v.T("web.audit.filter.date")}
	for _, p := range auditPeriods {
		date.Options = append(date.Options, web.FilterValue{Value: p, Label: v.T("web.audit.period." + p)})
	}
	mods := web.Filter{Key: "module", Label: v.T("web.audit.col.module")}
	for _, o := range fc.Modules {
		mods.Options = append(mods.Options, web.FilterValue{Value: o.Value, Label: v.T("web.audit.module." + o.Value), Count: o.Count})
	}
	people := web.Filter{Key: "by", Label: v.T("web.audit.filter.person")}
	for _, o := range fc.People {
		label := o.Label
		if label == "" {
			label = o.Value[:8]
		}
		people.Options = append(people.Options, web.FilterValue{Value: o.Value, Label: label, Count: o.Count})
	}
	verbs := web.Filter{Key: "verb", Label: v.T("web.audit.filter.verb")}
	for _, o := range fc.Verbs {
		verbs.Options = append(verbs.Options, web.FilterValue{Value: o.Value, Label: verbLabel(v, o.Value), Count: o.Count})
	}
	return []web.Filter{date, mods, people, verbs}
}

func auditRowOf(ctx context.Context, v web.View, t web.Table, e auditlog.Entry, now time.Time) auditRow {
	row := auditRow{ID: e.ID, Action: actionLabel(v, e), Sensitive: e.Sensitive(),
		Module: v.T("web.audit.module." + e.Module()), IP: e.IP, Device: e.Device(), Open: openOn(t, "entry", e.ID.String())}
	row.Day, row.Time = dayAndTime(ctx, v, e.At, now)
	row.Who, row.Role = actorText(v, e)
	row.Code, row.Sub = e.Record()
	row.Code = roleName(v, row.Code)
	if row.Code == "" && row.Sub == "" {
		row.Sub = entityLabel(v, e.EntityType)
	}
	return row
}

// actorText is who made the change and, under it, the roles they hold now (the log keeps the
// person, not the role they acted under).
func actorText(v web.View, e auditlog.Entry) (string, string) {
	switch {
	case e.ActorKind == "job":
		return v.T("web.audit.actor.job"), ""
	case e.ActorKind == "system" || e.ActorID == nil:
		return v.T("web.audit.actor.system"), ""
	}
	name := e.ActorName
	if name == "" {
		name = v.T("web.audit.actor.unknown")
	}
	var rs []string
	for _, k := range e.ActorRoles {
		if k == "student" || k == "applicant" {
			continue
		}
		rs = append(rs, v.T("role.name."+k))
	}
	if len(rs) > 2 {
		rs = append(rs[:2], "+"+strconv.Itoa(len(rs)-2))
	}
	return name, strings.Join(rs, " · ")
}

// actionLabel is the action in words: its own catalogue entry (audit.action.<action>) when it
// has one, else "Approved marks sheet" from the verb's entry and the action's other segments.
func actionLabel(v web.View, e auditlog.Entry) string {
	key := "audit.action." + string(e.Action)
	if s := i18n.T(v.Locale, key); s != key {
		return s
	}
	segs := strings.Split(string(e.Action), ".")
	entity := strings.ReplaceAll(strings.Join(segs[:max(len(segs)-1, 0)], " "), "_", " ")
	return strings.TrimSpace(strings.NewReplacer("{verb}", verbLabel(v, e.Verb()), "{entity}", entity).
		Replace(v.T("web.audit.action_fmt")))
}

// verbLabel is "Approved" for approve; an unknown verb is shown as written.
func verbLabel(v web.View, verb string) string {
	key := "web.audit.verb." + verb
	if s := i18n.T(v.Locale, key); s != key {
		return s
	}
	s := strings.ReplaceAll(verb, "_", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// entityLabel is an entity type in words ("role assignment").
func entityLabel(v web.View, typ string) string {
	key := "web.audit.entity." + typ
	if s := i18n.T(v.Locale, key); s != key {
		return s
	}
	return strings.ReplaceAll(typ, "_", " ")
}

// dayAndTime is "Today" / "Yesterday" / "3 Nov" and "10:02", in the school's time.
func dayAndTime(ctx context.Context, v web.View, at, now time.Time) (string, string) {
	local, today := dash.Now(ctx, fixedClock{at}), dash.Today(dash.Now(ctx, fixedClock{now}))
	day := dash.Today(local)
	switch {
	case day.Equal(today):
		return v.T("web.audit.today"), local.Format("15:04")
	case day.Equal(today.AddDate(0, 0, -1)):
		return v.T("web.audit.yesterday"), local.Format("15:04")
	}
	return shortDate(v, local), local.Format("15:04")
}

// zoneName is the school's time zone as the footer says it ("WAT").
func zoneName(ctx context.Context, now time.Time) string {
	name, _ := dash.Now(ctx, fixedClock{now}).Zone()
	return name
}

// auditDrawer is the entry's drawer; rows (the page) give its previous and next links.
func (h *handlers) auditDrawer(ctx context.Context, v web.View, t web.Table, e auditlog.Entry, rows []auditRow) *auditEntry {
	d := &auditEntry{Title: actionLabel(v, e), ID: e.ID, Ref: auditRef(e.ID), Sensitive: e.Sensitive(),
		Close: here(t), Reason: e.Reason, Changes: readableChanges(ctx, v, e.Changes())}
	local := dash.Now(ctx, fixedClock{e.At})
	name, _ := local.Zone()
	d.When = strings.TrimSpace(weekday(v, local) + " " + admDate(v, local) + ", " + local.Format("15:04:05") + " " + name)
	d.Who, d.As = actorText(v, e)
	code, sub := e.Record()
	code = roleName(v, code)
	d.Record = join(" · ", sub, code)
	if d.Record == "" {
		d.Record = entityLabel(v, e.EntityType)
	}
	d.RecordHref = recordHref(e)
	d.Client = join(" · ", e.IP, e.Device())
	if code != "" && d.Title != "" {
		d.Title = d.Title + " · " + code
	}
	for i, r := range rows {
		if r.ID != e.ID {
			continue
		}
		if i > 0 {
			d.Prev = rows[i-1].Open
		}
		if i < len(rows)-1 {
			d.Next = rows[i+1].Open
		}
	}
	if rel, err := h.d.AuditLog.Related(ctx, e); err == nil {
		for _, x := range rel {
			who, _ := actorText(v, x)
			local := dash.Now(ctx, fixedClock{x.At})
			d.Related = append(d.Related, auditRelated{Label: join(" · ", actionLabel(v, x), who),
				When: shortDate(v, local) + " " + local.Format("15:04"), Href: openOn(t, "entry", x.ID.String()),
				Done: strings.HasSuffix(string(x.Action), "approve") || strings.HasSuffix(string(x.Action), "confirm")})
		}
	}
	return d
}

func weekday(v web.View, t time.Time) string { return dash.Weekday(v, t, true) }

// recordHref is the page of an entry's record, for the kinds that have one.
func recordHref(e auditlog.Entry) string {
	switch e.EntityType {
	case "student":
		return "/admin/students/" + e.EntityID.String()
	case "staff", "user":
		return "/admin/staff/" + e.EntityID.String()
	case "role_assignment":
		if id := uuidField(e, "UserID"); id != "" {
			return "/admin/staff/" + id + "?tab=roles"
		}
	case "org_unit", "orgunit":
		return "/admin/structure/" + e.EntityID.String()
	case "marks_sheet":
		return "/admin/marks/" + e.EntityID.String()
	}
	return ""
}

func uuidField(e auditlog.Entry, name string) string {
	if v := e.Field(name); v != "" {
		if _, err := uuid.Parse(v); err == nil {
			return v
		}
	}
	return ""
}

// auditExportOf is the export dialog for the list as filtered.
// total is the export's own count (ExportCount); over: more than MaxExport, so it can't go.
func auditExportOf(v web.View, t web.Table, period string, total int, over bool, fb c.FilterBarProps) *auditExport {
	x := &auditExport{Count: web.Number(v, total), Period: v.T("web.audit.period." + period), Close: here(t), Back: here(t),
		Hidden: t.Keep(""), Values: true, Over: over}
	if over {
		x.Count = web.Number(v, auditlog.MaxExport) + "+"
		x.Alert = strings.ReplaceAll(v.T("web.audit.export.too_many"), "{n}", web.Number(v, auditlog.MaxExport))
	}
	var chips []string
	for _, ch := range fb.Chips {
		if strings.HasPrefix(ch.Field, v.T("web.audit.filter.date")) {
			continue
		}
		chips = append(chips, ch.Field+" "+ch.Value)
	}
	if len(chips) == 0 {
		x.Scope = v.T("web.audit.export.everything")
	} else {
		x.Scope = strings.Join(chips, " · ")
	}
	return x
}

// auditExportPost downloads the list as filtered as CSV, with the reason logged first.
func (h *handlers) auditExportPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.audit.title")
	if err := r.ParseForm(); err != nil {
		h.problem(w, r, err)
		return
	}
	back := r.PostFormValue("back")
	if !strings.HasPrefix(back, auditPath) {
		back = auditPath
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, back, nil)
	if err != nil { // a malformed address: export the plain list's default view
		back = auditPath
		req, _ = http.NewRequestWithContext(ctx, http.MethodGet, back, nil)
	}
	t := listTable(req, auditPath, "entry", "export")
	f, period := auditFilter(ctx, h, t)
	values, withIP := r.PostFormValue("values") != "", r.PostFormValue("ip") != ""
	covered := map[string]any{"Period": period, "View": string(f.View), "Module": f.Module, "Verb": f.Verb, "Query": f.Query,
		"Values": values, "IP": withIP}
	if f.Actor != nil {
		covered["Actor"] = f.Actor.String()
	}
	out, err := h.d.AuditLog.Export(ctx, f, r.PostFormValue("reason"), covered)
	if err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) && (ae.Code == "audit.export.reason" || ae.Code == "audit.export.too_many") {
			n, over, _ := h.d.AuditLog.ExportCount(ctx, f)
			x := auditExportOf(v, t, period, n, over, t.Filters(v, "", n))
			x.Reason, x.Values, x.IP = r.PostFormValue("reason"), values, withIP
			if ae.Code == "audit.export.reason" {
				x.ReasonErr = v.T("web.audit.export.reason_needed")
			} else {
				x.Alert = strings.ReplaceAll(v.T("web.audit.export.too_many"), "{n}", web.Number(v, auditlog.MaxExport))
			}
			r2 := r.Clone(ctx)
			r2.URL = req.URL
			h.renderAudit(w, r2, http.StatusUnprocessableEntity, x)
			return
		}
		h.problem(w, r, err)
		return
	}
	name := fmt.Sprintf("audit-log-%s.csv", dash.Now(ctx, h.d.Clock).Format("2006-01-02-1504"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	head := []string{"id", "occurred_at", "actor", "actor_roles", "action", "module", "sensitive", "record_type", "record_id",
		"record", "reason"}
	if withIP {
		head = append(head, "ip", "device")
	}
	if values {
		head = append(head, "changes")
	}
	_ = cw.Write(head)
	for _, e := range out.Entries {
		who, roles := actorText(v, e)
		code, sub := e.Record()
		row := []string{e.ID.String(), e.At.UTC().Format(time.RFC3339), who, roles, string(e.Action), e.Module(),
			strconv.FormatBool(e.Sensitive()), e.EntityType, e.EntityID.String(), join(" · ", code, sub), e.Reason}
		if withIP {
			row = append(row, e.IP, e.Device())
		}
		if values {
			var parts []string
			for _, ch := range e.Changes() {
				parts = append(parts, ch.Name+": "+ch.Before+" → "+ch.After)
			}
			row = append(row, strings.Join(parts, "; "))
		}
		_ = cw.Write(csvSafe(row))
	}
	cw.Flush()
}

// roleName is a role key in words ("department_secretary" → "Department secretary").
func roleName(v web.View, s string) string {
	if s == "" || strings.ContainsAny(s, " -/") {
		return s
	}
	if n := i18n.T(v.Locale, "role.name."+s); n != "role.name."+s {
		return n
	}
	return s
}

// readableChanges are the drawer's rows: ids that mean nothing to a reader left out, times in
// the school's time, roles and yes/no in words, field names split ("ValidFrom" → "Valid from").
func readableChanges(ctx context.Context, v web.View, fs []auditlog.Field) []auditlog.Field {
	var out []auditlog.Field
	for _, f := range fs {
		if f.Name == "ID" || ((strings.HasSuffix(f.Name, "ID") || strings.HasSuffix(f.Name, "By")) && isID(f.Before) && isID(f.After)) {
			continue
		}
		val := func(s string) string {
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return admTime(ctx, v, t)
			}
			switch s {
			case "true":
				return v.T("web.yes")
			case "false":
				return v.T("web.no")
			}
			if f.Name == "Role" {
				return roleName(v, s)
			}
			return s
		}
		out = append(out, auditlog.Field{Name: words(f.Name), Before: val(f.Before), After: val(f.After)})
	}
	return out
}

func isID(s string) bool {
	if s == "" {
		return true
	}
	_, err := uuid.Parse(s)
	return err == nil
}

// words splits a Go field name: "ValidFrom" → "Valid from", "ScopeID" → "Scope ID".
func words(name string) string {
	var parts []string
	rs := []rune(name)
	start := 0
	for i := 1; i < len(rs); i++ {
		lower := func(r rune) bool { return r >= 'a' && r <= 'z' }
		upper := func(r rune) bool { return r >= 'A' && r <= 'Z' }
		if upper(rs[i]) && (lower(rs[i-1]) || (i+1 < len(rs) && lower(rs[i+1]) && upper(rs[i-1]))) {
			parts = append(parts, string(rs[start:i]))
			start = i
		}
	}
	parts = append(parts, string(rs[start:]))
	for i := 1; i < len(parts); i++ {
		if strings.ToUpper(parts[i]) != parts[i] {
			parts[i] = strings.ToLower(parts[i])
		}
	}
	return strings.Join(parts, " ")
}

func cloneValues(q url.Values) url.Values {
	out := url.Values{}
	for k, vs := range q {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

// monthRuns names the months that have left the database, consecutive months as one range:
// "March 2024 – June 2024, September 2024". A month prune kept is never covered by a range.
func monthRuns(v web.View, months []time.Time) string {
	sort.Slice(months, func(i, j int) bool { return months[i].Before(months[j]) })
	name := func(m time.Time) string { return dash.Month(v, m, false) + " " + strconv.Itoa(m.Year()) }
	var parts []string
	for i := 0; i < len(months); {
		j := i
		for j+1 < len(months) && months[j+1].Equal(months[j].AddDate(0, 1, 0)) {
			j++
		}
		if j == i {
			parts = append(parts, name(months[i]))
		} else {
			parts = append(parts, name(months[i])+" – "+name(months[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// auditCount is a tab's count, "10,000+" at the cap.
func auditCount(v web.View, n int) string {
	if n >= auditlog.CountCap {
		return web.Number(v, auditlog.CountCap) + "+"
	}
	return web.Number(v, n)
}

// auditRef is how an entry is cited: AUD-7C3DFEBE0D1C. Ids are UUIDv7, whose first characters are
// the time (entries weeks apart share them), so the reference is the id's last twelve: random.
func auditRef(id uuid.UUID) string {
	s := id.String()
	return "AUD-" + strings.ToUpper(s[len(s)-12:])
}

// countText puts a formatted count in a catalogue string's {n}.
func countText(s, n string) string { return strings.ReplaceAll(s, "{n}", n) }

// csvSafe keeps a spreadsheet from reading a cell as a formula.
func csvSafe(row []string) []string {
	for i, s := range row {
		if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
			row[i] = "'" + s
		}
	}
	return row
}
