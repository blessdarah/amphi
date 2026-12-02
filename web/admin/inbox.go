package admin

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"unisys/internal/foundation/inbox"
	"unisys/internal/foundation/rules"
	"unisys/internal/tenancy"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// The staff Inbox (A-22, Paper P6-22 "Waiting on me"): every decision waiting on the caller,
// from every module, grouped by when it is due or by type. Each row opens the page where the
// decision is taken; the Inbox itself decides nothing.

// Inbox is what the pages need of the inbox module (inbox.Service).
type Inbox interface {
	WaitingOnMe(ctx context.Context, f inbox.Filter) (inbox.Box, error)
	Count(ctx context.Context) (total, overdue int, err error)
}

type inboxPage struct {
	Box      inbox.Box
	Group    inbox.Group
	By       string // due, type
	Query    string
	Sections []inboxSection
	Now      time.Time
	Zone     *time.Location
}

// inboxSection is one band of rows: "Overdue 2", "Due today", or a type.
type inboxSection struct {
	Key   string // overdue, today, this_week, later, or a kind
	Label string
	Tone  string // danger, warning, neutral
	Items []inbox.Item
}

func (h *handlers) inboxPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.inbox.title")
	if h.d.Inbox == nil {
		web.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	p := inboxPage{Group: inbox.Group(q.Get("group")), By: "due", Query: strings.TrimSpace(q.Get("q")),
		Now: dash.Now(ctx, h.d.Clock), Zone: schoolLocation(ctx)}
	if !slices.Contains(inbox.Groups, p.Group) {
		p.Group = ""
	}
	if q.Get("by") == "type" {
		p.By = "type"
	}
	box, err := h.d.Inbox.WaitingOnMe(ctx, inbox.Filter{Group: p.Group, Query: p.Query})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Box = box
	p.Sections = inboxSections(v, p)
	web.Render(w, r, http.StatusOK, v, inboxView(v, h.inboxShell(r, v, p), p))
}

// inboxSections bands the items by when they are due (Paper P6-22), or by type.
func inboxSections(v web.View, p inboxPage) []inboxSection {
	if p.By == "type" {
		var out []inboxSection
		for _, k := range inbox.Kinds {
			s := inboxSection{Key: string(k), Label: v.T("web.inbox.kind." + string(k)), Tone: "neutral"}
			for _, it := range p.Box.Items {
				if it.Kind == k {
					s.Items = append(s.Items, it)
				}
			}
			if len(s.Items) > 0 {
				out = append(out, s)
			}
		}
		return out
	}
	bands := []inboxSection{
		{Key: string(inbox.WhenOverdue), Label: v.T("web.inbox.when.overdue"), Tone: "danger"},
		{Key: string(inbox.WhenToday), Label: strconvReplace(v.T("web.inbox.when.today"), "{date}", dash.ShortDate(v, p.Now.In(p.Zone))), Tone: "warning"},
		{Key: string(inbox.WhenThisWeek), Label: v.T("web.inbox.when.this_week"), Tone: "neutral"},
		{Key: string(inbox.WhenLater), Label: v.T("web.inbox.when.later"), Tone: "neutral"},
	}
	for _, it := range p.Box.Items {
		w := inbox.WhenOf(it, p.Now, p.Zone)
		for i := range bands {
			if bands[i].Key == string(w) {
				bands[i].Items = append(bands[i].Items, it)
			}
		}
	}
	out := bands[:0]
	for _, b := range bands {
		if len(b.Items) > 0 {
			out = append(out, b)
		}
	}
	return out
}

// inboxShell is the Inbox's shell: the views and, by type, the module families with counts.
func (h *handlers) inboxShell(r *http.Request, v web.View, p inboxPage) c.ShellProps {
	s := h.shell(r, v, "inbox", "")
	s.Title, s.Tag, s.Footnote = v.T("web.inbox.title"), "", v.T("web.inbox.delegation_note")
	views := []c.NavItem{
		{Label: v.T("web.inbox.view.waiting"), Icon: c.IconInbox, Href: "/admin/inbox", Count: countOrEmpty(p.Box.Total), Active: p.Group == ""},
		{Label: v.T("web.inbox.view.others"), Icon: c.IconClock},
		{Label: v.T("web.inbox.view.done"), Icon: c.IconCheck},
	}
	var types []c.NavItem
	for _, g := range inbox.Groups {
		types = append(types, c.NavItem{Label: v.T("web.inbox.group." + string(g)), Icon: groupIcon(g),
			Href: "/admin/inbox?group=" + string(g), Count: countOrEmpty(p.Box.ByGroup[g]), Active: p.Group == g})
	}
	s.Groups = []c.NavGroup{{Label: v.T("web.inbox.views"), Items: views}, {Label: v.T("web.inbox.by_type"), Items: types}}
	return s
}

func countOrEmpty(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func groupIcon(g inbox.Group) c.IconName {
	switch g {
	case inbox.GroupStudents:
		return c.IconStudents
	case inbox.GroupMoney:
		return c.IconMoney
	case inbox.GroupMarks:
		return c.IconCheck
	}
	return c.IconAcademics
}

// inboxHref keeps the page's filters and changes one.
func inboxHref(p inboxPage, key, val string) string {
	vals := map[string]string{"group": string(p.Group), "q": p.Query}
	if p.By == "type" {
		vals["by"] = "type"
	}
	vals[key] = val
	var parts []string
	for _, k := range []string{"group", "by", "q"} {
		if vals[k] != "" {
			parts = append(parts, k+"="+url.QueryEscape(vals[k]))
		}
	}
	if len(parts) == 0 {
		return "/admin/inbox"
	}
	return "/admin/inbox?" + strings.Join(parts, "&")
}

// inboxBadge is the rail's count: what waits on the caller ("" when nothing, or no Inbox).
func (h *handlers) inboxBadge(ctx context.Context) string {
	if h.d.Inbox == nil {
		return ""
	}
	n, _, err := h.d.Inbox.Count(ctx)
	if err != nil || n == 0 {
		return ""
	}
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}

// inboxRailHref is where the rail's Inbox goes ("" without an Inbox: greyed).
func inboxRailHref(h *handlers) string {
	if h.d.Inbox == nil {
		return ""
	}
	return "/admin/inbox"
}

// ---------- row words ----------

// itemTitle: "Status change · Ndi Clovis Tamfu".
func itemTitle(v web.View, it inbox.Item) string {
	return join(" · ", v.T("web.inbox.kind."+string(it.Kind)), it.Subject)
}

// itemLine: "From Samuel Tanyi · Students · Suspend".
func itemLine(v web.View, it inbox.Item) string {
	from := ""
	if it.FromName != "" {
		from = strconvReplace(v.T("web.inbox.from"), "{name}", it.FromName)
	}
	return join(" · ", from, v.T("web.inbox.group."+string(inbox.GroupOf(it.Kind))), itemDetail(v, it))
}

// itemDetail says the module's detail in words.
func itemDetail(v web.View, it inbox.Item) string {
	d := it.Detail
	switch it.Kind {
	case inbox.KindFacultyProposal:
		return v.T("web.structure.type." + d)
	case inbox.KindHeadAppointment:
		role, unit, _ := strings.Cut(d, " · ")
		return join(" · ", v.T("role.name."+role), unit)
	case inbox.KindCurriculum:
		return v.T("web.inbox.stage." + d)
	case inbox.KindAcademicRules:
		var ss []rules.Section
		for _, s := range strings.Split(d, ", ") {
			if s != "" {
				ss = append(ss, rules.Section(s))
			}
		}
		return sectionsText(v, ss)
	case inbox.KindOfferings:
		n, _ := strconv.Atoi(d)
		return count(v.T(plural(n, "web.inbox.offerings_one", "web.inbox.offerings")), n)
	case inbox.KindStatusRequest, inbox.KindStatusRecord:
		return v.T("web.admin.students.kind." + d)
	case inbox.KindMarksSheet:
		return v.T("web.inbox.marks_stage." + d)
	case inbox.KindDeliberation:
		return v.T("web.inbox.deliberation_step." + d)
	case inbox.KindDocumentRequest:
		return v.T("web.inbox.document_kind." + d)
	case inbox.KindGradeAppeal:
		return v.T("web.inbox.appeal_step." + d)
	case inbox.KindResitSheet:
		return v.T("web.inbox.resit_step." + d)
	case inbox.KindOverCredit:
		return strconvReplace(v.T("web.inbox.over_credit"), "{n}", d)
	}
	return d
}

// itemDue: "Today, 17:00" or "Thu 28 Jan".
func itemDue(v web.View, p inboxPage, it inbox.Item) string {
	due := it.Due().In(p.Zone)
	if inbox.WhenOf(it, p.Now, p.Zone) == inbox.WhenToday {
		return strconvReplace(v.T("web.inbox.today_at"), "{time}", due.Format("15:04"))
	}
	return dash.ShortDate(v, due)
}

// itemSLA: "2 days over", "6 h left", "3 days left", and its tone.
func itemSLA(v web.View, p inboxPage, it inbox.Item) (string, c.Tone) {
	left := it.Due().Sub(p.Now)
	over := left < 0
	if over {
		left = -left
	}
	var n int
	var key string
	if left < 24*time.Hour {
		n, key = max(1, int(left.Hours())), "hours"
	} else {
		n, key = int(left.Hours()/24), "days"
	}
	if n == 1 && key == "days" {
		key = "day"
	}
	if over {
		return count(v.T("web.inbox.sla.over_"+key), n), c.Danger
	}
	tone := c.Success
	if key == "hours" {
		tone = c.Warning
	}
	return count(v.T("web.inbox.sla.left_"+key), n), tone
}

// schoolLocation is the school's time zone (UTC without one): "due today" is the school's today.
func schoolLocation(ctx context.Context) *time.Location {
	if t, ok := tenancy.From(ctx); ok && t.TimeZone != nil {
		return t.TimeZone
	}
	return time.UTC
}

func inboxTitle(v web.View, p inboxPage) string {
	if p.Group != "" {
		return v.T("web.inbox.group." + string(p.Group))
	}
	return v.T("web.inbox.view.waiting")
}

// inboxSub: "12 items need your decision · 2 overdue".
func inboxSub(v web.View, p inboxPage) string {
	if p.Box.Total == 0 {
		return ""
	}
	sub := count(v.T(plural(p.Box.Total, "web.inbox.sub_one", "web.inbox.sub")), p.Box.Total)
	if p.Box.Overdue > 0 {
		sub += " · " + count(v.T("web.inbox.sub_overdue"), p.Box.Overdue)
	}
	return sub
}

func inboxFoot(v web.View, p inboxPage) string {
	shown := 0
	for _, s := range p.Sections {
		shown += len(s.Items)
	}
	return v.T("web.inbox.foot") + " · " + strconvReplace(v.T("web.inbox.shown"), "{n}", strconv.Itoa(shown), "{total}", strconv.Itoa(p.Box.Total))
}

func unavailableText(v web.View, ks []inbox.Kind) string {
	names := make([]string, 0, len(ks))
	for _, k := range ks {
		names = append(names, v.T("web.inbox.kind."+string(k)))
	}
	return strconvReplace(v.T("web.inbox.unavailable_body"), "{kinds}", strings.Join(names, ", "))
}
