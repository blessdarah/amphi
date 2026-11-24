package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Students → Intake → Admissions (M05, Paper P3-12 and P3b-25): the intakes, an intake's
// overview, its set-up wizard, the review queue with bulk decisions, an application's record and
// the score import. Who sees what follows the service: intake managers (admissions officer,
// registrar) set intakes up; officers vet; Deans and the registrar read; anyone else hears that
// applicant files hold personal data. The admission lists, letters and offers pages are another
// flow (the lists agent's), linked from here.

// admissionIntakeRoutes are the intakes, the queue, the records and the score import. An
// intake's sub-pages (/admin/admissions/{intake}/queue …) share their shape with the lists pages
// (lists, letters, offers, waitlist) and with applications/{id}, which ServeMux can't tell apart
// as literals, so they go through one dispatcher on {intake}/{page}: admissionsIntakePage.
func (h *handlers) admissionIntakeRoutes(mux *http.ServeMux) {
	// Students → Intake → Admissions (M05, Paper P3-12): intakes and review
	mux.HandleFunc("GET /admin/admissions", web.RequireUser(h.admissionsList))
	mux.HandleFunc("GET /admin/admissions/new", web.RequireUser(h.newIntake))
	mux.HandleFunc("POST /admin/admissions/new", web.RequireUser(h.createIntake))
	mux.HandleFunc("GET /admin/admissions/{intake}", web.RequireUser(h.intakeOverview))
	mux.HandleFunc("GET /admin/admissions/applications/{id}", web.RequireUser(h.applicationRecord))
	mux.HandleFunc("GET /admin/admissions/applications/{id}/documents/{key}", web.RequireUser(h.applicationDocument))
	mux.HandleFunc("POST /admin/admissions/applications/{id}/{verb}", web.RequireUser(h.vetApplication))
	mux.HandleFunc("POST /admin/admissions/applications/{id}/documents/{key}/{verb}", web.RequireUser(h.reviewApplicationDocument))
	// The queue's bulk decision: no other page posts three segments under an intake.
	mux.HandleFunc("POST /admin/admissions/{intake}/{page}/{item}", web.RequireUser(func(w http.ResponseWriter, r *http.Request) {
		if !h.admissionsIntakePage(w, r, r.PathValue("page")) {
			h.problem(w, r, apperr.NotFound("not_found"))
		}
	}))

	// TEMPORARY (intake branch only): the lists agent's dispatcher registers these four patterns
	// and calls admissionsIntakePage at merge; drop this block then.
	intakePage := web.RequireUser(func(w http.ResponseWriter, r *http.Request) {
		if !h.admissionsIntakePage(w, r, r.PathValue("page")) {
			h.problem(w, r, apperr.NotFound("not_found"))
		}
	})
	mux.HandleFunc("GET /admin/admissions/{intake}/{page}", intakePage)
	mux.HandleFunc("POST /admin/admissions/{intake}/{page}", intakePage)
	mux.HandleFunc("GET /admin/admissions/{intake}/{page}/{item}", intakePage)
	mux.HandleFunc("POST /admin/admissions/{intake}/{page}/{item}/{verb}", intakePage)
	// END TEMPORARY
}

// admissionsIntakePage serves this flow's pages under an intake: GET setup, preview, queue,
// scores and scores/template; POST setup, scores, open, close, archive, delete and queue/bulk.
// It returns false for any other page (the lists, letters, offers and waitlist pages are another
// flow's). The request's {intake} path value is the intake.
func (h *handlers) admissionsIntakePage(w http.ResponseWriter, r *http.Request, page string) bool {
	item := r.PathValue("item")
	var fn http.HandlerFunc
	switch {
	case r.Method == http.MethodGet && item == "":
		fn = map[string]http.HandlerFunc{"setup": h.intakeSetup, "preview": h.intakePreview, "queue": h.reviewQueue, "scores": h.scoresPage}[page]
	case r.Method == http.MethodGet && page == "scores" && item == "template":
		fn = h.scoresTemplate
	case r.Method == http.MethodPost && item == "":
		switch page {
		case "setup":
			fn = h.saveIntakeSetup
		case "scores":
			fn = h.scoresUpload
		case "open", "close", "archive", "delete":
			r.SetPathValue("verb", page)
			fn = h.changeIntakeStatus
		}
	case r.Method == http.MethodPost && page == "queue" && item == "bulk" && r.PathValue("verb") == "":
		fn = h.bulkDecide
	}
	if fn == nil {
		return false
	}
	fn(w, r)
	return true
}

const admissionsPath = "/admin/admissions"

func intakePath(id uuid.UUID, more ...string) string {
	return admissionsPath + "/" + id.String() + strings.Join(more, "")
}

func applicationPath(id uuid.UUID) string { return admissionsPath + "/applications/" + id.String() }

// admProblem: a 403 about applicant files is the "Admissions is for the admissions team" page
// (Paper P3-12 States C); anything else is the usual problem page.
func (h *handlers) admProblem(w http.ResponseWriter, r *http.Request, err error) {
	if errCode(err) == "admission.personal_data" {
		v := web.NewView(r, "web.admissions.no_access.title")
		web.Render(w, r, http.StatusForbidden, v, lockedState(v, v.T("web.admissions.no_access.title"), v.T("web.admissions.no_access.body"), true))
		return
	}
	h.problem(w, r, err)
}

// intakeOf reads the {intake} of the path.
func (h *handlers) intakeOf(w http.ResponseWriter, r *http.Request) (admission.IntakeView, bool) {
	id, err := uuid.Parse(r.PathValue("intake"))
	if err != nil {
		h.problem(w, r, admission.ErrIntakeNotFound)
		return admission.IntakeView{}, false
	}
	in, err := h.d.Admissions.GetIntake(r.Context(), id)
	if err != nil {
		h.admProblem(w, r, err)
		return admission.IntakeView{}, false
	}
	return in, true
}

// ---------- names and words ----------

func intakeName(v web.View, in admission.Intake) string {
	if v.Locale == "fr" && in.NameFR != "" {
		return in.NameFR
	}
	return in.NameEN
}

func programmeName(v web.View, p admission.ProgrammeInfo) string {
	if v.Locale == "fr" && p.NameFR != "" {
		return p.NameFR
	}
	return p.NameEN
}

func docLabel(v web.View, d admission.DocumentSpec) string {
	if v.Locale == "fr" && d.LabelFR != "" {
		return d.LabelFR
	}
	return d.LabelEN
}

func intakeStatus(v web.View, s admission.IntakeStatus) (string, c.Tone) {
	tone := c.Neutral
	switch s {
	case admission.IntakeOpen:
		tone = c.Success
	case admission.IntakeClosed:
		tone = c.Info
	}
	return v.T("web.admissions.status." + string(s)), tone
}

func routeText(v web.View, r admission.Route) string { return v.T("web.admissions.route." + string(r)) }

// appStage is the queue's stage badge (Paper P3-12 Review queue): what the application waits on.
func appStage(v web.View, a admission.Application) (string, c.Tone) {
	switch {
	case a.Flagged && (a.Status.Open() || a.Status.Decided()):
		return v.T("web.admissions.stage.flagged"), c.Danger
	case a.Status == admission.StatusSubmitted:
		return v.T("web.admissions.stage.fee_due"), c.Neutral
	case a.Status == admission.StatusNeedsInfo:
		return v.T("web.admissions.stage.needs_info"), c.Warning
	case a.Status == admission.StatusInVetting && a.Score != nil:
		return v.T("web.admissions.stage.scored"), c.Info
	case a.Status == admission.StatusShortlisted, a.Status == admission.StatusAdmitted:
		return v.T("web.admissions.app_status." + string(a.Status)), c.Success
	case a.Status == admission.StatusWaitlisted:
		return v.T("web.admissions.app_status." + string(a.Status)), c.Warning
	case a.Status == admission.StatusInVetting:
		return v.T("web.admissions.app_status." + string(a.Status)), c.Info
	}
	return v.T("web.admissions.app_status." + string(a.Status)), c.Neutral
}

func appStatus(v web.View, s admission.Status) (string, c.Tone) {
	switch s {
	case admission.StatusShortlisted, admission.StatusAdmitted:
		return v.T("web.admissions.app_status." + string(s)), c.Success
	case admission.StatusWaitlisted, admission.StatusNeedsInfo:
		return v.T("web.admissions.app_status." + string(s)), c.Warning
	case admission.StatusInVetting, admission.StatusSubmitted:
		return v.T("web.admissions.app_status." + string(s)), c.Info
	}
	return v.T("web.admissions.app_status." + string(s)), c.Neutral
}

func fullName(a admission.Application) string {
	return strings.TrimSpace(a.GivenNames + " " + a.FamilyName)
}

// scoreText is a score with one decimal, "—" without.
func scoreText(v web.View, s *float64) string {
	if s == nil {
		return "—"
	}
	out := strconv.FormatFloat(*s, 'f', 1, 64)
	if v.Locale == "fr" {
		out = strings.ReplaceAll(out, ".", ",")
	}
	return out
}

func dayText(v web.View, t time.Time) string { return shortDate(v, t) }

func dateRange(v web.View, from, to time.Time) string {
	return shortDate(v, from) + " – " + shortDate(v, to)
}

func places(in admission.Intake) int {
	n := 0
	for _, p := range in.Programmes {
		n += p.Places
	}
	return n
}

// facultiesOf are the faculties of an intake's programmes, in programme order, with their codes.
func facultiesOf(in admission.IntakeView) ([]uuid.UUID, map[uuid.UUID]string) {
	var out []uuid.UUID
	codes := map[uuid.UUID]string{}
	for _, p := range in.Programmes {
		info := in.Info[p.ProgrammeID]
		if _, ok := codes[info.FacultyID]; !ok {
			out = append(out, info.FacultyID)
			codes[info.FacultyID] = info.FacultyCode
		}
	}
	return out, codes
}

// deanLink is a faculty list the caller approves (the Dean reaches their faculty's list from here).
type deanLink struct {
	Label, Href string
}

func (h *handlers) deanLinks(ctx context.Context, v web.View, in admission.IntakeView) []deanLink {
	if in.Status == admission.IntakeDraft {
		return nil
	}
	fs, codes := facultiesOf(in)
	var out []deanLink
	for _, f := range fs {
		if h.d.Admissions.CanApproveList(ctx, f) {
			out = append(out, deanLink{Label: strconvReplace(v.T("web.admissions.dean_list"), "{faculty}", codes[f]),
				Href: intakePath(in.ID, "/lists/", f.String())})
		}
	}
	return out
}

// ---------- the Students panel's INTAKE entries ----------

// admissionsNav is what the Students panel shows of admissions to the caller (Paper P3-00,
// P3b-00): Admissions with the intakes under way, the review queue of the current intake with what
// still waits on a decision, its lists, letters and offers, each for whoever has the right.
type admissionsNav struct {
	Read     bool // the caller reads intakes (managers and readers of applications)
	Intakes  int  // not archived
	Current  *admission.IntakeView
	ToReview int
	Vet      bool
	Lists    string // the lists page, or the Dean's faculty list
	Offers   bool
}

func (h *handlers) admissionsNav(ctx context.Context) admissionsNav {
	var n admissionsNav
	if h.d.Admissions == nil {
		return n
	}
	all, err := h.d.Admissions.ListIntakes(ctx, nil)
	if err != nil {
		return n
	}
	n.Read = true
	for i := range all {
		if all[i].Status != admission.IntakeArchived {
			n.Intakes++
		}
	}
	n.Current = currentIntake(all)
	if n.Current == nil {
		return n
	}
	n.Vet = h.d.Admissions.CanVet(ctx)
	n.Offers = h.d.Admissions.CanManageOffers(ctx)
	if n.Vet {
		if counts, err := h.d.Admissions.QueueCounts(ctx, n.Current.ID); err == nil {
			n.ToReview = toReview(counts)
		}
		n.Lists = intakePath(n.Current.ID, "/lists")
	} else if fs, _ := facultiesOf(*n.Current); len(fs) > 0 {
		for _, f := range fs {
			if h.d.Admissions.CanApproveList(ctx, f) {
				n.Lists = intakePath(n.Current.ID, "/lists/", f.String())
				break
			}
		}
	}
	return n
}

// readsAdmissions: the caller opens the intakes (the Students rail opens there for them).
func (h *handlers) readsAdmissions(ctx context.Context) bool {
	if h.d.Admissions == nil {
		return false
	}
	_, err := h.d.Admissions.ListIntakes(ctx, nil)
	return err == nil
}

// currentIntake is the intake the queue and lists are about: the newest open or closed one,
// else the newest draft.
func currentIntake(all []admission.IntakeView) *admission.IntakeView {
	for i := range all {
		if all[i].Status == admission.IntakeOpen || all[i].Status == admission.IntakeClosed {
			return &all[i]
		}
	}
	for i := range all {
		if all[i].Status == admission.IntakeDraft {
			return &all[i]
		}
	}
	return nil
}

func toReview(counts map[admission.Status]int) int {
	return counts[admission.StatusSubmitted] + counts[admission.StatusInVetting] + counts[admission.StatusNeedsInfo]
}

func countOrEmpty(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// admissionsItems are the INTAKE group's admissions entries for the caller.
func (h *handlers) admissionsItems(ctx context.Context, v web.View, item func(key, label string, icon c.IconName, href, count string) c.NavItem) []c.NavItem {
	n := h.admissionsNav(ctx)
	if !n.Read {
		return nil
	}
	out := []c.NavItem{item("admissions", v.T("web.admin.rail.students_admissions"), c.IconInbox, admissionsPath, countOrEmpty(n.Intakes))}
	if n.Current == nil {
		return out
	}
	if n.Vet {
		out = append(out, item("queue", v.T("web.admissions.nav.queue"), c.IconList, intakePath(n.Current.ID, "/queue"), countOrEmpty(n.ToReview)))
	}
	if n.Lists != "" {
		out = append(out, item("lists", v.T("web.admissions.nav.lists"), c.IconCheck, n.Lists, ""))
	}
	if n.Offers {
		out = append(out,
			item("letters", v.T("web.admissions.nav.letters"), c.IconBell, intakePath(n.Current.ID, "/letters"), ""),
			item("offers", v.T("web.admissions.nav.offers"), c.IconChart, intakePath(n.Current.ID, "/offers"), ""))
	}
	return out
}

// ---------- the intakes (/admin/admissions) ----------

type intakesPage struct {
	Rows      []intakeRow
	Manage    bool
	Any       bool // any intake at all (else the empty state)
	Notice    string
	Tabs      []c.Tab
	Search    c.SearchProps
	Pager     c.PagerProps
	Table     web.Table
	YearLabel string
}

type intakeRow struct {
	In   admission.IntakeView
	Dean []deanLink
}

var intakeTabs = []admission.IntakeStatus{admission.IntakeOpen, admission.IntakeDraft, admission.IntakeClosed, admission.IntakeArchived}

func (h *handlers) admissionsList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.title")
	all, err := h.d.Admissions.ListIntakes(ctx, nil)
	if err != nil {
		h.admProblem(w, r, err)
		return
	}
	t := listTable(r, admissionsPath)
	status := t.Get("status")
	if !slices.Contains(intakeTabs, admission.IntakeStatus(status)) {
		status = ""
	}
	q := strings.ToLower(t.Get("q"))
	p := intakesPage{Manage: h.d.Admissions.CanManageIntakes(ctx), Any: len(all) > 0,
		Notice: admNotice(v, r.URL.Query().Get("done"), "")}
	counts := map[admission.IntakeStatus]int{}
	var rows []admission.IntakeView
	for _, in := range all {
		if q != "" && !strings.Contains(strings.ToLower(in.Code), q) && !strings.Contains(strings.ToLower(in.NameEN+" "+in.NameFR), q) {
			continue
		}
		counts[in.Status]++
		if status == "" || string(in.Status) == status {
			rows = append(rows, in)
		}
	}
	p.Tabs = []c.Tab{{Label: v.T("web.admissions.tab.all"), Href: t.Href("status", ""), Count: strconv.Itoa(len(all)), Active: status == ""}}
	for _, s := range intakeTabs {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admissions.status." + string(s)), Href: t.Href("status", string(s)),
			Count: strconv.Itoa(counts[s]), Active: status == string(s)})
	}
	page := web.Slice(&t, rows)
	for _, in := range page {
		p.Rows = append(p.Rows, intakeRow{In: in, Dean: h.deanLinks(ctx, v, in)})
	}
	p.Table = t
	p.Search = c.SearchProps{Action: t.Path, Value: t.Get("q"), Placeholder: v.T("web.admissions.search_intakes"), Hidden: t.Keep("q")}
	p.Pager = t.Pager(v, len(rows), len(page))
	web.Render(w, r, http.StatusOK, v, intakesView(v, h.studentsShell(r, v, "admissions"), p))
}

// ---------- an intake's overview (/admin/admissions/{intake}) ----------

type intakeOverviewPage struct {
	In          admission.IntakeView
	Manage, Vet bool
	Offers      bool
	Counts      map[admission.Status]int
	Total       int
	Lines       map[uuid.UUID]admission.ProgrammeLine
	Dean        []deanLink
	Confirm     string // close, archive, discard: the dialog asking first
	Notice      string
	Alert       string
}

func (h *handlers) intakeOverview(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	h.renderOverview(w, r, http.StatusOK, in, "")
}

func (h *handlers) renderOverview(w http.ResponseWriter, r *http.Request, status int, in admission.IntakeView, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.title")
	q := r.URL.Query()
	p := intakeOverviewPage{In: in, Manage: h.d.Admissions.CanManageIntakes(ctx), Vet: h.d.Admissions.CanVet(ctx),
		Offers: h.d.Admissions.CanManageOffers(ctx), Lines: map[uuid.UUID]admission.ProgrammeLine{},
		Notice: admNotice(v, q.Get("done"), ""), Alert: alert}
	if in.Status != admission.IntakeDraft {
		if counts, err := h.d.Admissions.QueueCounts(ctx, in.ID); err == nil {
			p.Counts = counts
			for _, n := range counts {
				p.Total += n
			}
		}
		if lists, err := h.d.Admissions.Lists(ctx, in.ID); err == nil {
			for _, l := range lists {
				for _, line := range l.Programmes {
					p.Lines[line.ProgrammeID] = line
				}
			}
		}
		p.Dean = h.deanLinks(ctx, v, in)
	}
	if p.Manage {
		switch ask := q.Get("confirm"); {
		case ask == "close" && in.Status == admission.IntakeOpen, ask == "archive" && in.Status == admission.IntakeClosed,
			ask == "discard" && in.Status == admission.IntakeDraft:
			p.Confirm = ask
		}
	}
	web.Render(w, r, status, v, intakeOverviewView(v, h.studentsShell(r, v, "admissions"), p))
}

// changeIntakeStatus is Open, Close, Archive and Discard (delete a draft).
func (h *handlers) changeIntakeStatus(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	var err error
	done := ""
	switch r.PathValue("verb") {
	case "open":
		_, err = h.d.Admissions.OpenIntake(ctx, in.ID, version)
		done = "opened"
	case "close":
		_, err = h.d.Admissions.CloseIntake(ctx, in.ID, version)
		done = "closed"
	case "archive":
		_, err = h.d.Admissions.ArchiveIntake(ctx, in.ID, version)
		done = "archived"
	case "delete":
		if err = h.d.Admissions.DeleteIntake(ctx, in.ID, version); err == nil {
			redirect(w, r, admissionsPath+"?done=discarded")
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	if err == nil {
		redirect(w, r, intakePath(in.ID, "?done=", done))
		return
	}
	if denied(err) {
		h.admProblem(w, r, err)
		return
	}
	v := web.NewView(r, "web.admissions.title")
	if r.PathValue("verb") == "open" { // back to Review and open with what the core said
		w.Header().Set("HX-Replace-Url", intakePath(in.ID, "/setup?step=6"))
		r.URL.RawQuery = "step=6"
		h.renderSetup(w, r, http.StatusUnprocessableEntity, &in, 6, nil, admErr(v, err))
		return
	}
	w.Header().Set("HX-Replace-Url", intakePath(in.ID))
	r.URL.RawQuery = ""
	h.renderOverview(w, r, http.StatusUnprocessableEntity, in, admErr(v, err))
}

// admErr is an error in words: a field's rule from web.admissions.invalid.<field> when there is
// one, the code's text otherwise.
func admErr(v web.View, err error) string {
	if e := apperr.As(err); e.Status < 500 {
		if f, ok := e.Params["field"].(string); ok {
			if s := v.T("web.admissions.invalid." + f); s != "web.admissions.invalid."+f {
				return s
			}
		}
		if e.Code == apperr.CodeConflict {
			return v.T("web.table.changed")
		}
	}
	return message(v.Locale, err)
}

// admField is the field an error is about ("" when none).
func admField(err error) string {
	e := apperr.As(err)
	switch e.Code {
	case "admission.code_taken":
		return "code"
	case "admission.unknown_year":
		return "academicYearId"
	}
	f, _ := e.Params["field"].(string)
	return f
}

// lastSecond is the last second of day in the school's time zone (a deadline typed as a date).
func (h *handlers) lastSecond(ctx context.Context, day time.Time) time.Time {
	loc := dash.Now(ctx, h.d.Clock).Location()
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, loc)
}

// dayOf reads a date input (2026-08-14).
func dayOf(s string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	return t, err == nil
}

// admNotice is the one-off notice after an action (?done=), from web.admissions.done.<done>.
func admNotice(v web.View, done, n string) string {
	key := "web.admissions.done." + done
	if done == "" || strings.ContainsAny(done, "./") || v.T(key) == key {
		return ""
	}
	return strings.ReplaceAll(v.T(key), "{n}", n)
}
