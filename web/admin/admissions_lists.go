package admin

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/actor"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Students → Admissions, part 2 (M05; Paper P3-12 "Dean approves admission list", "Decision
// letters · preview and send", "Waitlist management"; P3b-27 "Offers overview"): each faculty's
// admission list, which the admissions officer sends to the Dean of the faculty; the Dean's page
// to approve it or return it with a comment (never the sender's own list); the decision letters
// of the approved lists; the offers board, where the officer records the acceptance fee that
// hands the person to the matriculation ready list (M06); and the waitlist, which fills the
// places that offers released. Every page asks the admission service what the caller may do.

// ---------- routing: the page is a path value (see routes.go) ----------

// The dispatchers below also serve the intake flow's pages (admissionsIntakePage in admissions.go).
func (h *handlers) admissionsPage(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("page") {
	case "lists":
		h.admissionLists(w, r)
	case "letters":
		h.decisionLetters(w, r)
	case "offers":
		h.offersBoard(w, r)
	case "waitlist":
		h.waitlist(w, r)
	default:
		if !h.admissionsIntakePage(w, r, r.PathValue("page")) {
			web.NotFound(w, r)
		}
	}
}

func (h *handlers) admissionsPost(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("page") {
	case "letters":
		h.sendDecisionLetters(w, r)
	case "waitlist":
		h.offerWaitlist(w, r)
	default:
		if !h.admissionsIntakePage(w, r, r.PathValue("page")) {
			web.NotFound(w, r)
		}
	}
}

func (h *handlers) admissionsItem(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("page") != "lists" {
		if !h.admissionsIntakePage(w, r, r.PathValue("page")) {
			web.NotFound(w, r)
		}
		return
	}
	h.admissionList(w, r)
}

func (h *handlers) admissionsItemPost(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("page") + "/" + r.PathValue("verb") {
	case "lists/send":
		h.sendAdmissionList(w, r)
	case "lists/approve":
		h.approveAdmissionList(w, r)
	case "lists/return":
		h.returnAdmissionList(w, r)
	case "offers/fee":
		h.recordAcceptanceFee(w, r)
	default:
		if !h.admissionsIntakePage(w, r, r.PathValue("page")) {
			web.NotFound(w, r)
		}
	}
}

// ---------- what the pages share ----------

// admIntake is the intake a page is about, with names in the page's language.
type admIntake struct {
	admission.IntakeView
	Name      string
	Faculties map[uuid.UUID]string // faculty names
	Codes     map[uuid.UUID]string // faculty codes (ADM-FS-…)
	FacultyOf map[uuid.UUID]uuid.UUID
}

func (a admIntake) Href(page string) string {
	return "/admin/admissions/" + a.ID.String() + "/" + page
}

func (a admIntake) programme(v web.View, id uuid.UUID) (code, name string) {
	info, ok := a.Info[id]
	if !ok {
		return "—", "—"
	}
	return info.Code, pick(v.Locale, info.NameEN, info.NameFR)
}

// pick is the French text in French, else the English.
func pick(locale, en, fr string) string {
	if locale == "fr" && fr != "" {
		return fr
	}
	return en
}

// loadIntake reads the {intake} of the URL; on failure the page is already answered.
func (h *handlers) loadIntake(w http.ResponseWriter, r *http.Request, v web.View) (admIntake, bool) {
	id, err := uuid.Parse(r.PathValue("intake"))
	if err != nil {
		web.NotFound(w, r)
		return admIntake{}, false
	}
	in, err := h.d.Admissions.GetIntake(r.Context(), id)
	if err != nil {
		h.problem(w, r, err)
		return admIntake{}, false
	}
	a := admIntake{IntakeView: in, Name: pick(v.Locale, in.NameEN, in.NameFR), Faculties: map[uuid.UUID]string{},
		Codes: map[uuid.UUID]string{}, FacultyOf: map[uuid.UUID]uuid.UUID{}}
	for id, info := range in.Info {
		a.FacultyOf[id] = info.FacultyID
		a.Codes[info.FacultyID] = info.FacultyCode
		a.Faculties[info.FacultyID] = info.FacultyCode
	}
	if units, err := h.d.Units.Structure(r.Context(), true); err == nil {
		for _, f := range units.Faculties {
			if _, ok := a.Faculties[f.ID]; ok {
				a.Faculties[f.ID] = f.Name(v.Locale)
			}
		}
	}
	return a, true
}

// admCrumbs: Students › the intake › the page.
func listCrumbs(v web.View, in admIntake, more ...c.Crumb) []c.Crumb {
	out := []c.Crumb{{Label: v.T("web.shell.students"), Href: "/admin/students"},
		{Label: in.Name, Href: "/admin/admissions/" + in.ID.String()}}
	return append(out, more...)
}

// admApps are the intake's applications the caller reads in these statuses (all: none given).
func (h *handlers) admApps(ctx context.Context, intake uuid.UUID, statuses ...admission.Status) ([]admission.Application, error) {
	items, _, err := h.d.Admissions.Queue(ctx, admission.QueueFilter{IntakeID: intake, Statuses: statuses}, 10000)
	return items, err
}

func appName(a admission.Application) string {
	return strings.TrimSpace(a.GivenNames + " " + a.FamilyName)
}

func listScoreText(s *float64) string {
	if s == nil {
		return "—"
	}
	return strconv.FormatFloat(*s, 'f', -1, 64)
}

// admDate is "28 Aug 2026" in the page's language.
func admDate(v web.View, t time.Time) string {
	return strconv.Itoa(t.Day()) + " " + dash.Month(v, t, true) + " " + strconv.Itoa(t.Year())
}

// admTime is "28 Aug 2026, 10:12" in the school's time.
func admTime(ctx context.Context, v web.View, t time.Time) string {
	t = dash.Now(ctx, fixedClock{t})
	return admDate(v, t) + ", " + t.Format("15:04")
}

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

// ---------- the lists of an intake (P3-12) ----------

type admListsPage struct {
	In           admIntake
	Rows         []admListRow
	CanSend      bool
	Ready        int // approved lists whose letters wait
	Flash, Alert string
}

type admListRow struct {
	admission.FacultyList
	Name, Label string
	Codes       []string
}

func listLabel(in admIntake, l *admission.AdmissionList) string {
	if l == nil {
		return ""
	}
	return l.Label(in.Codes[l.FacultyID], in.Code)
}

func (h *handlers) admissionLists(w http.ResponseWriter, r *http.Request) {
	h.renderLists(w, r, http.StatusOK, "")
}

func (h *handlers) renderLists(w http.ResponseWriter, r *http.Request, status int, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.lists.title")
	in, ok := h.loadIntake(w, r, v)
	if !ok {
		return
	}
	lists, err := h.d.Admissions.Lists(ctx, in.ID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := admListsPage{In: in, CanSend: h.d.Admissions.CanVet(ctx), Alert: alert}
	for _, fl := range lists {
		row := admListRow{FacultyList: fl, Name: in.Faculties[fl.FacultyID], Label: listLabel(in, fl.List)}
		for _, l := range fl.Programmes {
			code, _ := in.programme(v, l.ProgrammeID)
			row.Codes = append(row.Codes, code)
		}
		if fl.Status == admission.ListApproved && fl.List.LettersSentAt == nil {
			p.Ready++
		}
		p.Rows = append(p.Rows, row)
	}
	slices.SortFunc(p.Rows, func(a, b admListRow) int { return strings.Compare(a.Name, b.Name) })
	if r.URL.Query().Get("done") == "sent" {
		p.Flash = v.T("web.admissions.lists.flash_sent")
	}
	web.Render(w, r, status, v, admListsView(v, h.studentsShell(r, v, "admissions"), p))
}

func listStatus(v web.View, fl admission.FacultyList) (string, c.Tone) {
	switch fl.Status {
	case admission.ListPending:
		return v.T("web.admissions.lists.status.pending"), c.Warning
	case admission.ListReturned:
		return v.T("web.admissions.lists.status.returned"), c.Danger
	case admission.ListApproved:
		if fl.List != nil && fl.List.LettersSentAt != nil {
			return v.T("web.admissions.lists.status.letters_sent"), c.Success
		}
		return v.T("web.admissions.lists.status.approved"), c.Success
	}
	return v.T("web.admissions.lists.status.draft"), c.Neutral
}

// sendable: the faculty's list can go to the Dean now (not sent yet, or returned).
func sendable(fl admission.FacultyList) bool {
	return fl.Status == admission.ListDraft || fl.Status == admission.ListReturned
}

func facultyParam(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("item"))
	return id, err == nil
}

// sendAdmissionList sends a faculty's list to its Dean (a returned one as the next round).
func (h *handlers) sendAdmissionList(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admissions.lists.title")
	faculty, ok := facultyParam(r)
	intake, err := uuid.Parse(r.PathValue("intake"))
	if !ok || err != nil {
		web.NotFound(w, r)
		return
	}
	back := "/admin/admissions/" + intake.String() + "/lists"
	if r.PostFormValue("from") == "list" {
		back += "/" + faculty.String()
	}
	if _, err := h.d.Admissions.SendList(r.Context(), intake, faculty); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", back)
		if r.PostFormValue("from") == "list" {
			h.renderList(w, r, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
			return
		}
		h.renderLists(w, r, http.StatusUnprocessableEntity, message(v.Locale, err))
		return
	}
	redirect(w, r, back+"?done=sent")
}

// ---------- one faculty's list: the Dean's page (P3-12 "Dean approves admission list") ----------

type admListPage struct {
	In          admIntake
	FL          admission.FacultyList
	Name, Label string
	Tab         string
	Tabs        []c.Tab
	Lines       []admLine
	Apps        []admAppRow
	Pager       c.PagerProps
	Mine        bool // the caller sent it
	CanApprove  bool // the Dean of the faculty, while it waits
	CanSend     bool
	Sender      string
	Signed      string
	Dialog      string // approve, return
	Comment     string
	CommentErr  string
	Flash       string
	Alert       string
	Trail       []admStep
}

type admLine struct {
	admission.ProgrammeLine
	Code, Name string
}

type admAppRow struct {
	ID                 uuid.UUID
	Name, Number, Code string
	Score              string
	Rank               int
}

type admStep struct {
	Title, Sub string
	Tone       c.Tone // Success done, Warning waiting, Danger returned, Neutral not yet
}

func (p admListPage) Href(extra string) string {
	return p.In.Href("lists/" + p.FL.FacultyID.String() + extra)
}

func (h *handlers) admissionList(w http.ResponseWriter, r *http.Request) {
	h.renderList(w, r, http.StatusOK, nil, "")
}

// listForm is the approve or return dialog as posted, to show it again with its error.
type listForm struct {
	Dialog, Comment, Err string
}

func (h *handlers) renderList(w http.ResponseWriter, r *http.Request, status int, form *listForm, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.lists.title")
	in, ok := h.loadIntake(w, r, v)
	if !ok {
		return
	}
	faculty, ok := facultyParam(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	lists, err := h.d.Admissions.Lists(ctx, in.ID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	n := slices.IndexFunc(lists, func(fl admission.FacultyList) bool { return fl.FacultyID == faculty })
	if n < 0 {
		h.problem(w, r, admission.ErrListNotFound)
		return
	}
	fl := lists[n]
	q := r.URL.Query()
	p := admListPage{In: in, FL: fl, Name: in.Faculties[faculty], Label: listLabel(in, fl.List), Alert: alert,
		CanSend: h.d.Admissions.CanVet(ctx) && sendable(fl)}
	a, _ := actor.From(ctx)
	if fl.List != nil {
		p.Mine = fl.List.SentBy == a.UserID
		p.Sender = h.personName(ctx, v, a.UserID, fl.List.SentBy)
	}
	p.CanApprove = fl.Status == admission.ListPending && !p.Mine && h.d.Admissions.CanApproveList(ctx, faculty)
	if p.CanApprove {
		if me, err := h.d.Me.Get(ctx); err == nil {
			p.Signed = strings.TrimSpace(me.GivenNames + " " + me.FamilyName)
		}
		switch {
		case form != nil:
			p.Dialog, p.Comment, p.CommentErr = form.Dialog, form.Comment, form.Err
		case q.Get("approve") == "1":
			p.Dialog = "approve"
		case q.Get("return") == "1":
			p.Dialog = "return"
		}
	}
	switch q.Get("done") {
	case "approved", "returned", "sent":
		p.Flash = v.T("web.admissions.lists.flash_" + q.Get("done"))
	}
	for _, l := range fl.Programmes {
		code, name := in.programme(v, l.ProgrammeID)
		p.Lines = append(p.Lines, admLine{ProgrammeLine: l, Code: code, Name: name})
	}
	slices.SortFunc(p.Lines, func(a, b admLine) int { return strings.Compare(a.Code, b.Code) })

	t := listTable(r, p.Href(""), "done", "approve", "return")
	p.Tab = t.Get("tab")
	if !slices.Contains([]string{"admitted", "waitlist", "not_admitted"}, p.Tab) {
		p.Tab = ""
	}
	tab := func(key, label string, n int) c.Tab {
		return c.Tab{Label: v.T("web.admissions.lists.tab." + label), Href: t.Href("tab", key), Count: web.Number(v, n), Active: p.Tab == key}
	}
	p.Tabs = []c.Tab{tab("", "programmes", len(fl.Programmes)), tab("admitted", "admitted", fl.Admit),
		tab("waitlist", "waitlist", fl.Waitlist), tab("not_admitted", "not_admitted", fl.NotAdmitted)}
	if p.Tab != "" {
		rows, err := h.facultyApps(ctx, v, in, faculty, p.Tab)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		fitPage(&t, len(rows))
		p.Apps = web.Slice(&t, rows)
		p.Pager = t.Pager(v, len(rows), len(p.Apps))
	}
	p.Trail = listTrail(ctx, v, in, fl, p.Sender)
	web.Render(w, r, status, v, admListView(v, h.studentsShell(r, v, "admissions"), p))
}

// facultyApps are the applicants on one tab of a faculty's list: admitted (shortlisted, or
// admitted from the list), the waitlist with each one's rank in its programme, or those not
// admitted who chose a programme of the faculty.
func (h *handlers) facultyApps(ctx context.Context, v web.View, in admIntake, faculty uuid.UUID, tab string) ([]admAppRow, error) {
	var statuses []admission.Status
	switch tab {
	case "admitted":
		statuses = []admission.Status{admission.StatusShortlisted, admission.StatusAdmitted}
	case "waitlist":
		statuses = []admission.Status{admission.StatusWaitlisted}
	default:
		statuses = []admission.Status{admission.StatusNotAdmitted}
	}
	apps, err := h.admApps(ctx, in.ID, statuses...)
	if err != nil {
		return nil, err
	}
	inFaculty := func(p uuid.UUID) bool { return in.FacultyOf[p] == faculty }
	var keep []admission.Application
	for _, a := range apps {
		if tab == "not_admitted" {
			if slices.ContainsFunc(a.Choices, inFaculty) {
				keep = append(keep, a)
			}
		} else if a.DecisionProgrammeID != nil && inFaculty(*a.DecisionProgrammeID) {
			keep = append(keep, a)
		}
	}
	rank := map[uuid.UUID]int{}
	if tab == "waitlist" {
		byProg := map[uuid.UUID][]admission.Application{}
		for _, a := range keep {
			byProg[*a.DecisionProgrammeID] = append(byProg[*a.DecisionProgrammeID], a)
		}
		for _, list := range byProg {
			for i, a := range admission.RankWaitlist(list) {
				rank[a.ID] = i + 1
			}
		}
	}
	out := make([]admAppRow, 0, len(keep))
	for _, a := range keep {
		row := admAppRow{ID: a.ID, Name: appName(a), Number: a.Number, Score: listScoreText(a.Score), Rank: rank[a.ID], Code: "—"}
		switch {
		case a.DecisionProgrammeID != nil:
			row.Code, _ = in.programme(v, *a.DecisionProgrammeID)
		case len(a.Choices) > 0:
			row.Code, _ = in.programme(v, a.Choices[0])
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b admAppRow) int {
		return cmp.Or(strings.Compare(a.Code, b.Code), cmp.Compare(a.Rank, b.Rank), strings.Compare(a.Number, b.Number))
	})
	return out, nil
}

// personName is who sent a list: "you", their name when the caller may read people, else
// "an admissions officer".
func (h *handlers) personName(ctx context.Context, v web.View, me, user uuid.UUID) string {
	if user == me {
		return v.T("web.admissions.lists.you")
	}
	if p, err := h.d.Roles.Person(ctx, user); err == nil {
		return strings.TrimSpace(p.GivenNames + " " + p.FamilyName)
	}
	return v.T("web.admissions.lists.an_officer")
}

// listTrail is the approval trail under the list: the intake opened, the decisions, the send,
// the Dean's decision.
func listTrail(ctx context.Context, v web.View, in admIntake, fl admission.FacultyList, sender string) []admStep {
	opened := admStep{Title: v.T("web.admissions.lists.trail.opened"), Sub: admDate(v, in.OpensOn), Tone: c.Success}
	if in.Status == admission.IntakeDraft {
		opened.Tone = c.Neutral
	}
	decided := fl.Admit + fl.Waitlist + fl.NotAdmitted
	decisions := admStep{Title: count(v.T("web.admissions.lists.trail.decided"), decided), Tone: c.Success,
		Sub: v.T("web.admissions.lists.trail.all_decided")}
	if fl.Open > 0 {
		decisions.Tone, decisions.Sub = c.Warning, count(v.T("web.admissions.lists.trail.open"), fl.Open)
	}
	sent := admStep{Title: v.T("web.admissions.lists.trail.sent"), Sub: v.T("web.admissions.lists.trail.not_sent"), Tone: c.Neutral}
	dean := admStep{Title: v.T("web.admissions.lists.trail.dean"), Sub: "—", Tone: c.Neutral}
	if l := fl.List; l != nil {
		sent.Tone = c.Success
		sent.Sub = "v" + strconv.Itoa(l.Round) + " · " + sender + " · " + admTime(ctx, v, l.SentAt)
		switch l.Status {
		case admission.ListPending:
			dean.Tone, dean.Sub = c.Warning, strconvReplace(v.T("web.admissions.lists.trail.waiting"), "{date}", admDate(v, in.ListDueOn))
		case admission.ListApproved:
			dean.Tone, dean.Sub = c.Success, strconvReplace(v.T("web.admissions.lists.trail.approved"), "{date}", admTime(ctx, v, *l.DecidedAt))
		case admission.ListReturned:
			dean.Tone, dean.Sub = c.Danger, strconvReplace(v.T("web.admissions.lists.trail.returned"), "{date}", admTime(ctx, v, *l.DecidedAt))
		}
	}
	return []admStep{opened, decisions, sent, dean}
}

func listVersion(r *http.Request) int { return formVersion(r) }

// decideList runs the Dean's approval or return, then shows the list with done, or why not.
// The list's own sender hears that they can't decide it (admission.own_list).
func (h *handlers) decideList(w http.ResponseWriter, r *http.Request, dialog, done string,
	do func(ctx context.Context, intake, faculty uuid.UUID, version int, comment string) error) {
	v := web.NewView(r, "web.admissions.lists.title")
	faculty, ok := facultyParam(r)
	intake, err := uuid.Parse(r.PathValue("intake"))
	if !ok || err != nil {
		web.NotFound(w, r)
		return
	}
	here := "/admin/admissions/" + intake.String() + "/lists/" + faculty.String()
	comment := strings.TrimSpace(r.PostFormValue("comment"))
	if dialog == "return" && comment == "" {
		w.Header().Set("HX-Replace-Url", here+"?return=1")
		h.renderList(w, r, http.StatusUnprocessableEntity, &listForm{Dialog: dialog, Err: v.T("web.admissions.lists.return.comment_required")}, "")
		return
	}
	if err := do(r.Context(), intake, faculty, listVersion(r), comment); err != nil {
		if denied(err) && errCode(err) != "admission.own_list" {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", here)
		h.renderList(w, r, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, here+"?done="+done)
}

func (h *handlers) approveAdmissionList(w http.ResponseWriter, r *http.Request) {
	h.decideList(w, r, "approve", "approved", func(ctx context.Context, intake, faculty uuid.UUID, version int, comment string) error {
		_, err := h.d.Admissions.ApproveList(ctx, intake, faculty, version, comment)
		return err
	})
}

func (h *handlers) returnAdmissionList(w http.ResponseWriter, r *http.Request) {
	h.decideList(w, r, "return", "returned", func(ctx context.Context, intake, faculty uuid.UUID, version int, comment string) error {
		_, err := h.d.Admissions.ReturnList(ctx, intake, faculty, version, comment)
		return err
	})
}

// listBanner is the line at the top of the Dean's page: who it waits on, or what happened.
func listBanner(v web.View, p admListPage) (tone c.Tone, title, body string) {
	l := p.FL.List
	switch p.FL.Status {
	case admission.ListPending:
		due := strconvReplace(v.T("web.admissions.lists.banner.due"), "{date}", admDate(v, p.In.ListDueOn))
		switch {
		case p.CanApprove:
			return c.Info, strconvReplace(v.T("web.admissions.lists.banner.on_you"), "{name}", p.Sender), due
		case p.Mine:
			return c.Info, v.T("web.admissions.lists.banner.own"), v.T("admission.own_list")
		}
		return c.Info, strconvReplace(v.T("web.admissions.lists.banner.with_dean"), "{name}", p.Sender), due
	case admission.ListReturned:
		return c.Danger, v.T("web.admissions.lists.banner.returned"), l.Comment
	case admission.ListApproved:
		body := v.T("web.admissions.lists.banner.approved_body")
		if l.Comment != "" {
			body = strconvReplace(v.T("web.admissions.lists.banner.comment"), "{comment}", l.Comment)
		}
		return c.Success, v.T("web.admissions.lists.banner.approved"), body
	}
	if p.FL.Open > 0 {
		return c.Warning, count(v.T("web.admissions.lists.banner.open"), p.FL.Open), v.T("web.admissions.lists.banner.open_body")
	}
	return c.Neutral, v.T("web.admissions.lists.banner.draft"), v.T("web.admissions.lists.banner.draft_body")
}

func approveTitle(v web.View, fl admission.FacultyList) string {
	return count(v.T(plural(fl.Admit, "web.admissions.lists.approve.title_one", "web.admissions.lists.approve.title")), fl.Admit)
}

func approveBody(v web.View, fl admission.FacultyList) string {
	return strconvReplace(v.T("web.admissions.lists.approve.body"), "{programmes}", strconv.Itoa(len(fl.Programmes)),
		"{waitlist}", strconv.Itoa(fl.Waitlist))
}

func listFooter(v web.View, fl admission.FacultyList) string {
	return strconvReplace(v.T("web.admissions.lists.footer"), "{admit}", strconv.Itoa(fl.Admit), "{places}", strconv.Itoa(fl.Places),
		"{waitlist}", strconv.Itoa(fl.Waitlist), "{not}", strconv.Itoa(fl.NotAdmitted))
}

func lowestText(s *float64) string { return listScoreText(s) }

func unfilled(l admission.ProgrammeLine) int { return max(l.Places-l.Admit, 0) }
