package admin

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/web"
	c "unisys/web/components"
)

// The review queue (Paper P3-12 · Review queue, Bulk decision): an intake's applications by tab
// (to review, shortlisted, waitlisted, not admitted, all) with counts, the filters as chips,
// search by name or APP number, the score and documents, and the officer's bulk decisions.
// The queue is loaded whole for the intake (as far as the caller reads it) and paged here, so the
// match count and every filter's counts are exact.

// maxQueue is the most applications one intake's queue loads.
const maxQueue = 20000

var queueTabs = map[string][]admission.Status{
	"review":       {admission.StatusSubmitted, admission.StatusInVetting, admission.StatusNeedsInfo},
	"shortlisted":  {admission.StatusShortlisted},
	"waitlisted":   {admission.StatusWaitlisted},
	"not_admitted": {admission.StatusNotAdmitted},
	"all":          nil,
}

var queueTabOrder = []string{"review", "shortlisted", "waitlisted", "not_admitted", "all"}

type queuePage struct {
	In        admission.IntakeView
	Tab       string
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Table     web.Table
	Rows      []queueRow
	Vet       bool
	Bulk      *c.BulkProps
	Report    *c.BulkReportProps
	Notice    string
	Glance    string
	Footer    string
	Sort      string // "", score
	ScoreHref string
	Programme *admission.IntakeProgramme // the programme filtered on
	Line      *admission.ProgrammeLine   // its numbers (places meter)
	Lists     bool                       // the caller opens the lists page
	Empty     bool                       // the intake has no application at all
}

type queueRow struct {
	A       admission.Application
	Exam    string
	Docs    string // "5 of 6"
	Missing string // what's missing or rejected, in words
	DocsOK  bool
}

func (h *handlers) reviewQueue(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	h.renderQueue(w, r, in)
}

func (h *handlers) renderQueue(w http.ResponseWriter, r *http.Request, in admission.IntakeView) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.queue.title")
	t := listTable(r, intakePath(in.ID, "/queue"))
	tab := t.Get("tab")
	if _, ok := queueTabs[tab]; !ok {
		tab = "review"
	}
	counts, err := h.d.Admissions.QueueCounts(ctx, in.ID)
	if err != nil {
		h.admProblem(w, r, err)
		return
	}
	p := queuePage{In: in, Tab: tab, Vet: h.d.Admissions.CanVet(ctx), Sort: t.Get("sort"),
		Notice: admNotice(v, r.URL.Query().Get("done"), r.URL.Query().Get("n"))}
	p.Lists = p.Vet

	// The filters: programme, stage, route, score ≥, fee paid, flagged.
	f := admission.QueueFilter{IntakeID: in.ID, Statuses: queueTabs[tab], Query: t.Get("q")}
	if id, err := uuid.Parse(t.Get("programme")); err == nil {
		if ip, ok := in.Programme(id); ok {
			f.ProgrammeID, p.Programme = &id, &ip
		}
	}
	if stage := admission.Status(t.Get("stage")); stage != "" && (tab == "all" || slices.Contains(queueTabs[tab], stage)) {
		f.Statuses = []admission.Status{stage}
	}
	if rt := admission.Route(t.Get("route")); rt.Valid() {
		f.Route = &rt
	}
	if s, err := strconv.ParseFloat(t.Get("score"), 64); err == nil {
		f.MinScore = &s
	}
	if b := t.Get("fee"); b == "yes" || b == "no" {
		paid := b == "yes"
		f.FeePaid = &paid
	}
	if b := t.Get("flagged"); b == "yes" || b == "no" {
		flagged := b == "yes"
		f.Flagged = &flagged
	}
	apps, _, err := h.d.Admissions.Queue(ctx, f, maxQueue)
	if err != nil {
		h.admProblem(w, r, err)
		return
	}
	if p.Sort == "score" {
		slices.SortStableFunc(apps, func(a, b admission.Application) int {
			sa, sb := -1.0, -1.0
			if a.Score != nil {
				sa = *a.Score
			}
			if b.Score != nil {
				sb = *b.Score
			}
			switch {
			case sa > sb:
				return -1
			case sa < sb:
				return 1
			}
			return 0
		})
		p.ScoreHref = t.Href("sort", "")
	} else {
		p.Sort, p.ScoreHref = "", t.Href("sort", "score")
	}

	total := 0
	for _, n := range counts {
		total += n
	}
	p.Empty = total == 0
	tabCount := func(name string) int {
		if name == "all" {
			return total
		}
		n := 0
		for _, s := range queueTabs[name] {
			n += counts[s]
		}
		return n
	}
	for _, name := range queueTabOrder {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admissions.queue.tab." + name), Href: t.Href("tab", name, "stage", ""),
			Count: web.Number(v, tabCount(name)), Active: name == tab})
	}

	programmes := web.Filter{Key: "programme", Label: v.T("web.admissions.queue.programme")}
	for _, ip := range in.Programmes {
		programmes.Options = append(programmes.Options, web.FilterValue{Value: ip.ProgrammeID.String(), Label: in.Info[ip.ProgrammeID].Code})
	}
	stages := web.Filter{Key: "stage", Label: v.T("web.admissions.queue.stage")}
	stageList := queueTabs[tab]
	if tab == "all" {
		stageList = []admission.Status{admission.StatusSubmitted, admission.StatusInVetting, admission.StatusNeedsInfo, admission.StatusShortlisted,
			admission.StatusWaitlisted, admission.StatusNotAdmitted, admission.StatusAdmitted, admission.StatusWithdrawn}
	}
	if len(stageList) > 1 {
		for _, s := range stageList {
			stages.Options = append(stages.Options, web.FilterValue{Value: string(s), Label: v.T("web.admissions.app_status." + string(s)), Count: counts[s]})
		}
	}
	routes := web.Filter{Key: "route", Label: v.T("web.admissions.queue.route")}
	for _, o := range routeOptions(v) {
		routes.Options = append(routes.Options, web.FilterValue{Value: o.Value, Label: o.Label})
	}
	scores := web.Filter{Key: "score", Label: v.T("web.admissions.queue.score_min")}
	for _, s := range []string{"40", "50", "60", "70", "80"} {
		scores.Options = append(scores.Options, web.FilterValue{Value: s, Label: "≥ " + s})
	}
	if cur := t.Get("score"); f.MinScore != nil && !slices.ContainsFunc(scores.Options, func(o web.FilterValue) bool { return o.Value == cur }) {
		scores.Options = append(scores.Options, web.FilterValue{Value: cur, Label: "≥ " + cur})
	}
	yesNo := func(key, label string) web.Filter {
		return web.Filter{Key: key, Label: label, Options: []web.FilterValue{{Value: "yes", Label: v.T("web.admissions.yes")}, {Value: "no", Label: v.T("web.admissions.no")}}}
	}
	p.FilterBar = t.Filters(v, v.T(plural(len(apps), "web.admissions.queue.match_one", "web.admissions.queue.match")), len(apps),
		programmes, stages, routes, scores, yesNo("fee", v.T("web.admissions.queue.fee_paid")), yesNo("flagged", v.T("web.admissions.queue.flagged")))

	page := web.Slice(&t, apps)
	for _, a := range page {
		p.Rows = append(p.Rows, queueRowOf(v, in, a))
	}
	p.Table = t
	p.Search = c.SearchProps{Action: t.Path, Value: t.Get("q"), Placeholder: v.T("web.admissions.queue.search"), Hidden: t.Keep("q")}
	p.Pager = t.Pager(v, len(apps), len(page))

	shortlisted := 0
	if lists, err := h.d.Admissions.Lists(ctx, in.ID); err == nil {
		for _, l := range lists {
			shortlisted += l.Admit
			for i, line := range l.Programmes {
				if p.Programme != nil && line.ProgrammeID == p.Programme.ProgrammeID {
					p.Line = &l.Programmes[i]
				}
			}
		}
	}
	p.Glance = strconvReplace(v.T("web.admissions.queue.glance"), "{apps}", web.Number(v, total), "{places}", web.Number(v, places(in.Intake)),
		"{shortlisted}", web.Number(v, shortlisted), "{review}", web.Number(v, tabCount("review")))
	if p.Programme != nil {
		taken := 0
		if p.Line != nil {
			taken = p.Line.Admit
		}
		p.Footer = strconvReplace(v.T("web.admissions.queue.footer"), "{programme}", programmeName(v, in.Info[p.Programme.ProgrammeID]),
			"{places}", web.Number(v, p.Programme.Places), "{shortlisted}", web.Number(v, taken))
	}
	p.Report = web.BulkReportOf(r)
	if p.Vet && len(p.Rows) > 0 {
		p.Bulk = &c.BulkProps{Form: "queue-bulk", Action: intakePath(in.ID, "/queue/bulk"), Hidden: t.Bulk(v),
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"),
			Actions: []c.BulkAction{
				{Label: v.T("web.admissions.decide.shortlist"), Value: "shortlist", Confirm: v.T("web.admissions.decide.shortlist_body"),
					Reason: v.T("web.admissions.decide.note"), Field: decideField(v, p, "shortlist")},
				{Label: v.T("web.admissions.decide.waitlist"), Value: "waitlist", Confirm: v.T("web.admissions.decide.waitlist_body"),
					Reason: v.T("web.admissions.decide.note"), Field: decideField(v, p, "waitlist")},
				{Label: v.T("web.admissions.decide.not_admit"), Value: "not_admit", Danger: true, Confirm: v.T("web.admissions.decide.not_admit_body"),
					Reason: v.T("web.admissions.decide.reason")},
			}}
	}
	web.Render(w, r, http.StatusOK, v, queueView(v, h.studentsShell(r, v, "queue"), p))
}

// queueRowOf is one row: the exam in short, the documents as "n of m" and what's missing.
func queueRowOf(v web.View, in admission.IntakeView, a admission.Application) queueRow {
	row := queueRow{A: a, Exam: examShort(v, a.Exam)}
	verified := 0
	var missing []string
	for _, d := range in.Documents {
		got, ok := a.Document(d.Key)
		switch {
		case !ok:
			if d.Required {
				missing = append(missing, strconvReplace(v.T("web.admissions.docs.missing"), "{doc}", docLabel(v, d)))
			}
		case got.Status == admission.DocVerified:
			verified++
		case got.Status == admission.DocRejected:
			missing = append(missing, strconvReplace(v.T("web.admissions.docs.unclear"), "{doc}", docLabel(v, d)))
		}
	}
	row.Docs = strconvReplace(v.T("web.admissions.docs.n_of_m"), "{n}", strconv.Itoa(verified), "{m}", strconv.Itoa(len(in.Documents)))
	row.DocsOK = verified == len(in.Documents) && len(in.Documents) > 0
	row.Missing = strings.Join(missing, " · ")
	return row
}

// examShort is "GCE · A · 4 subjects".
func examShort(v web.View, e *admission.ExamResults) string {
	if e == nil {
		return "—"
	}
	parts := []string{v.T("web.admissions.exam." + e.Kind)}
	if e.Series != "" {
		parts = append(parts, e.Series)
	}
	if n := len(e.Subjects); n > 0 {
		parts = append(parts, count(v.T(plural(n, "web.admissions.exam.n_subject", "web.admissions.exam.n_subjects")), n))
	}
	return strings.Join(parts, " · ")
}

// bulkDecide is the bulk decision (Paper P3-12 · Bulk decision): shortlist or waitlist for each
// one's 1st choice or the programme chosen, or not admit with a reason; a note is optional.
func (h *handlers) bulkDecide(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.queue.title")
	b := web.BulkOf(r, intakePath(in.ID, "/queue"))
	d := admission.Decision{Outcome: admission.Outcome(b.Do), Reason: b.Reason}
	switch d.Outcome {
	case admission.OutcomeShortlist, admission.OutcomeWaitlist:
		if id, err := uuid.Parse(r.PostForm.Get("programme_" + b.Do)); err == nil {
			d.ProgrammeID = &id
		}
	case admission.OutcomeNotAdmit:
	default:
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	apps, _, err := h.d.Admissions.Queue(ctx, admission.QueueFilter{IntakeID: in.ID}, maxQueue)
	if err != nil {
		h.admProblem(w, r, err)
		return
	}
	names := make(map[uuid.UUID]string, len(apps))
	for _, a := range apps {
		names[a.ID] = a.Number + " · " + fullName(a)
	}
	var run web.BulkRun
	var refs []admission.Ref
	for _, it := range b.Items {
		if _, ok := names[it.ID]; ok { // not in this intake, or not the caller's to read: ignored
			refs = append(refs, admission.Ref{ID: it.ID, Version: it.Version})
		}
	}
	if d.Outcome == admission.OutcomeNotAdmit && d.Reason == "" {
		for _, ref := range refs {
			run.Add(names[ref.ID], v.T("admission.reason_required"))
		}
	} else if len(refs) > 0 {
		items, err := h.d.Admissions.DecideMany(ctx, refs, d)
		if err != nil {
			h.admProblem(w, r, err)
			return
		}
		for _, it := range items {
			run.Add(names[it.ID], bulkWhy(v, it.Err))
		}
	}
	report := run.Report(v, v.T(plural(run.OK, "web.admissions.bulk."+b.Do+"_one", "web.admissions.bulk."+b.Do)),
		v.T(plural(len(run.Failed), "web.admissions.bulk.failed_one", "web.admissions.bulk.failed")))
	h.renderQueue(w, web.Replay(w, r, b, report), in)
}

func decideOptions(v web.View, p queuePage) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.admissions.decide.first_choice")}}
	for _, ip := range p.In.Programmes {
		info := p.In.Info[ip.ProgrammeID]
		out = append(out, c.Option{Value: ip.ProgrammeID.String(), Label: info.Code + " · " + programmeName(v, info)})
	}
	return out
}

func decideSelected(p queuePage) string {
	if p.Programme == nil {
		return ""
	}
	return p.Programme.ProgrammeID.String()
}
