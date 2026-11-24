package admin

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/audit"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/web"
)

// A faculty's page has six tabs (Paper P0-03, "13 Navigation map"): Departments is the
// default, so links and the redirects after a form keep landing on it; the others open with
// ?tab=. Only Departments has a Paper design; the others follow the record-page patterns
// (facts, table cards, the permission state).
//   - Overview: what the faculty is, who leads it, what needs doing, what changed lately.
//   - Staff: everyone holding a role in the faculty or its departments (role.read).
//   - Programmes: its departments' programmes.
//   - Budget: not built; a state that says so.
//   - History: the audit log for the faculty, its departments and the roles in them.

const (
	tabDepartments = ""
	tabOverview    = "overview"
	tabStaff       = "staff"
	tabProgrammes  = "programmes"
	tabBudget      = "budget"
	tabHistory     = "history"

	unitHistoryPage = 50 // entries per page of the History tab
	recentItems     = 5  // on the Overview
)

func facultyTab(s string) string {
	switch s {
	case tabOverview, tabStaff, tabProgrammes, tabBudget, tabHistory:
		return s
	}
	return tabDepartments
}

type overviewTab struct {
	Leaders    []roles.Holder // roles held in the faculty itself (when the caller may read roles)
	CanRoles   bool
	Attention  []attention
	Recent     []historyRow
	CanHistory bool
}

// attention is something on the faculty waiting for someone.
type attention struct {
	Text string
	Href string // where to act; "" for none
	Link string
}

type staffTab struct {
	CanRead bool
	Q       string
	Unit    string         // a unit id, or "" for all
	Units   []orgunit.Node // the units with role holders, for the filter
	Counts  map[string]int // role holders by unit id
	Rows    []staffRow
	Total   int // before the search and the unit filter
}

type staffRow struct {
	H    roles.Holder
	Unit orgunit.Node
}

type progTab struct {
	Show   string // active (default), draft, closed, retired
	Q      string
	Counts map[string]int // by status, with the search
	Rows   []progRow
}

type progRow struct {
	P    programme.Programme
	Dept orgunit.Node
}

type historyTab struct {
	CanRead bool
	Failed  bool // the log couldn't be read: say so rather than "nothing recorded"
	Rows    []historyRow
	Older   string // the next page's href; "" at the end
	Newer   bool   // a later page: show "Newest" to go back
}

type historyRow struct {
	E    audit.Entry
	Text string // what happened, as a sentence
	Unit string // the faculty or department it concerns
	By   string
}

// loadTab fills the active tab, and only that one.
func (h *handlers) loadTab(ctx context.Context, v web.View, q url.Values, p *facultyPage) {
	p.Tab = facultyTab(q.Get("tab"))
	switch p.Tab {
	case tabOverview:
		p.Overview = h.overview(ctx, v, p)
	case tabStaff:
		p.Staff = h.staffOf(ctx, q, p.F)
	case tabProgrammes:
		p.Progs = h.programmesOf(ctx, q, p.F)
	case tabHistory:
		p.History = h.historyOf(ctx, v, q, p.F)
	}
}

func (h *handlers) overview(ctx context.Context, v web.View, p *facultyPage) *overviewTab {
	o := &overviewTab{CanRoles: h.d.Roles.CanRead(ctx), CanHistory: h.d.Units.CanReadHistory(ctx)}
	if o.CanRoles {
		if hs, err := h.d.Roles.Holders(ctx, roles.Filter{ScopeID: &p.F.ID, State: "current"}, 50); err == nil {
			o.Leaders = hs
		}
	}
	o.Attention = attentionFor(v, *p)
	if o.CanHistory {
		if es, err := h.d.Units.History(ctx, p.F.ID, nil, recentItems); err == nil {
			o.Recent = historyRows(v, p.F, es)
		}
	}
	return o
}

// attentionFor lists what's open on the faculty: its proposal, an empty Dean's post, heads to
// appoint and appointments waiting for a decision.
func attentionFor(v web.View, p facultyPage) []attention {
	var out []attention
	f := p.F
	if f.Status == orgunit.StatusProposed {
		out = append(out, attention{Text: v.T("web.structure.overview.att_proposed")})
	}
	if f.Status != orgunit.StatusActive {
		return out
	}
	if f.Head == nil && f.Pending == nil {
		a := attention{Text: v.T("web.structure.overview.att_no_dean")}
		if p.R.Appoint() {
			a.Href, a.Link = facultyHref(p, "tab=overview&appoint="+f.ID.String()), v.T("web.structure.appoint")
		}
		out = append(out, a)
	} else if f.Pending != nil && f.Head == nil {
		out = append(out, attention{Text: strconvReplace(v.T("web.structure.overview.att_pending_dean"), "{name}", f.Pending.Name)})
	}
	var vacant, pending []attention
	for _, d := range f.Departments {
		if d.Status != orgunit.StatusActive {
			continue
		}
		switch {
		case d.Head == nil && d.Pending == nil:
			a := attention{Text: strconvReplace(v.T("web.structure.overview.att_no_hod"), "{dept}", d.Name(v.Locale))}
			if p.R.Appoint() {
				a.Href, a.Link = facultyHref(p, "tab=overview&appoint="+d.ID.String()), v.T("web.structure.appoint")
			}
			vacant = append(vacant, a)
		case d.Head == nil:
			pending = append(pending, attention{Text: strconvReplace(v.T("web.structure.overview.att_pending_hod"),
				"{name}", d.Pending.Name, "{dept}", d.Name(v.Locale))})
		}
	}
	// A few are listed one by one; more become one line pointing at the filtered departments.
	if len(vacant) > attentionEach {
		vacant = []attention{{Text: count(v.T("web.structure.overview.att_n_no_hod"), len(vacant)),
			Href: facultyHref(p, "head=vacant"), Link: v.T("web.structure.overview.att_show")}}
	}
	if len(pending) > attentionEach {
		pending = []attention{{Text: count(v.T("web.structure.overview.att_n_pending_hod"), len(pending)),
			Href: facultyHref(p, "head=pending"), Link: v.T("web.structure.overview.att_show")}}
	}
	return append(append(out, vacant...), pending...)
}

// attentionEach is how many departments the Overview names one by one in a group.
const attentionEach = 3

// staffOf is everyone holding a current role in the faculty or one of its departments.
func (h *handlers) staffOf(ctx context.Context, q url.Values, f orgunit.Node) *staffTab {
	s := &staffTab{CanRead: h.d.Roles.CanRead(ctx), Q: strings.TrimSpace(q.Get("q")), Unit: q.Get("unit"), Counts: map[string]int{}}
	if !s.CanRead {
		return s
	}
	units := append([]orgunit.Node{f}, f.Departments...)
	for _, u := range units {
		if u.Status == orgunit.StatusRefused {
			continue
		}
		hs, err := h.d.Roles.Holders(ctx, roles.Filter{ScopeID: &u.ID, State: "current"}, 200)
		if err != nil || len(hs) == 0 {
			continue
		}
		s.Units = append(s.Units, u) // only units someone holds a role in: the filter stays short
		s.Counts[u.ID.String()] = len(hs)
		s.Total += len(hs)
		if s.Unit != "" && s.Unit != u.ID.String() {
			continue
		}
		// The faculty's own roles come first (it is first in units), then each department by
		// code; within a unit, the head before the others, then by name.
		slices.SortStableFunc(hs, func(a, b roles.Holder) int {
			if ha, hb := isHead(a.Role), isHead(b.Role); ha != hb {
				if ha {
					return -1
				}
				return 1
			}
			return strings.Compare(a.FamilyName+a.GivenNames, b.FamilyName+b.GivenNames)
		})
		for _, x := range hs {
			if s.Q == "" || strings.Contains(strings.ToLower(x.Name()), strings.ToLower(s.Q)) {
				s.Rows = append(s.Rows, staffRow{H: x, Unit: u})
			}
		}
	}
	return s
}

func isHead(role string) bool { return role == "dean" || role == "hod" }

// programmesOf is every programme its departments own, by department then code.
func (h *handlers) programmesOf(ctx context.Context, q url.Values, f orgunit.Node) *progTab {
	t := &progTab{Show: q.Get("show"), Q: strings.TrimSpace(q.Get("q")), Counts: map[string]int{}}
	switch t.Show {
	case "draft", "closed", "retired":
	default:
		t.Show = "active"
	}
	for _, d := range f.Departments {
		// Page through all of them: the counts on the status tabs must be whole.
		var after *string
		for range 50 {
			page, err := h.d.Programmes.List(ctx, programme.Filter{DepartmentID: &d.ID, Query: t.Q, After: after}, 200)
			if err != nil {
				break
			}
			for _, pr := range page.Items {
				t.Counts[string(pr.Status)]++
				if string(pr.Status) == t.Show {
					t.Rows = append(t.Rows, progRow{P: pr, Dept: d})
				}
			}
			if page.NextAfter == nil {
				break
			}
			after = page.NextAfter
		}
	}
	return t
}

func (h *handlers) historyOf(ctx context.Context, v web.View, q url.Values, f orgunit.Node) *historyTab {
	t := &historyTab{CanRead: h.d.Units.CanReadHistory(ctx)}
	if !t.CanRead {
		return t
	}
	before := parseCursor(q.Get("before"))
	t.Newer = before != nil
	es, err := h.d.Units.History(ctx, f.ID, before, unitHistoryPage+1)
	if err != nil {
		t.Failed = true
		return t
	}
	if len(es) > unitHistoryPage {
		es = es[:unitHistoryPage]
		next := es[len(es)-1].Next()
		t.Older = "/admin/structure/" + f.ID.String() + "?tab=history&before=" + formatCursor(next)
	}
	t.Rows = historyRows(v, f, es)
	return t
}

func formatCursor(c audit.Cursor) string {
	return strconv.FormatInt(c.At.UnixMicro(), 10) + "_" + c.ID.String()
}

func parseCursor(s string) *audit.Cursor {
	at, id, ok := strings.Cut(s, "_")
	if !ok {
		return nil
	}
	us, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return nil
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil
	}
	return &audit.Cursor{At: time.UnixMicro(us), ID: uid}
}

// record is what History needs from an entry's before and after: the role and the unit a role
// assignment or appointment was about.
type record struct {
	Role    string
	ScopeID *uuid.UUID
	UnitID  *uuid.UUID
}

func historyRows(v web.View, f orgunit.Node, es []audit.Entry) []historyRow {
	names := map[uuid.UUID]string{f.ID: f.Name(v.Locale)}
	for _, d := range f.Departments {
		names[d.ID] = d.Name(v.Locale)
	}
	out := make([]historyRow, 0, len(es))
	for _, e := range es {
		var r record
		for _, raw := range []json.RawMessage{e.Before, e.After} { // after wins
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &r)
			}
		}
		unit := e.EntityID
		switch {
		case r.UnitID != nil:
			unit = *r.UnitID
		case r.ScopeID != nil:
			unit = *r.ScopeID
		}
		row := historyRow{E: e, Unit: names[unit], By: e.ActorName}
		if e.ActorKind != "user" || row.By == "" {
			row.By = v.T("web.structure.history.system")
		}
		key := "web.structure.history.action." + strings.ReplaceAll(string(e.Action), ".", "_")
		text := v.T(key)
		if text == key {
			text = string(e.Action)
		}
		role := ""
		if r.Role != "" {
			role = v.T("web.access.short." + r.Role)
		}
		row.Text = strconvReplace(text, "{name}", e.Subject, "{role}", role, "{unit}", row.Unit)
		out = append(out, row)
	}
	return out
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func urlQuery(s string) string { return url.QueryEscape(s) }

// establishedText is the founding date, or a dash when it isn't recorded.
func establishedText(v web.View, u orgunit.Unit) string {
	if u.Established == nil {
		return "—"
	}
	return shortDate(v, *u.Established)
}
