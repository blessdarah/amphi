package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/rules"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Academics → Academic rules (A-08, Paper P1-08): the rules in force, the faculty overrides,
// one version with its draft, pending or decided state, a section's editor, and the history.
// The registrar drafts and submits; the Vice-Chancellor approves or rejects; everyone else
// reads what is in force (the Dean view).

// ---------- page state ----------

type rulesPage struct {
	Manage, Approve bool
	Tab             string // university, faculties
	Current         int    // this academic year
	InForce         rules.Effective
	InForceLabel    string
	InForceSince    int
	Open            *rules.View // the university's open change (draft or pending)
	Overrides       map[rules.Section]int
	Faculties       []facultyRules
	FacultyOptions  []c.Option
	Earliest        int // the first year a new university change may apply from
	Defaults        bool
	DefaultsForm    defaultsForm
	NewOverride     *overrideForm
	Flash, Alert    string
}

type defaultsForm struct {
	Year   string
	Send   bool
	Errs   map[string]string
	Alert  string
	Years  []c.Option
	SendOK bool // sending at once is offered (not while onboarding: it is approved at once anyway)
}

type overrideForm struct {
	Faculty, Year string
	Years         []c.Option
	Errs          map[string]string
	Alert         string
}

// facultyRules is one faculty on the Faculty overrides tab.
type facultyRules struct {
	ID       uuid.UUID
	Name     string
	InForce  *rules.View // its override in force this year
	Versions []rules.View
}

type rulesVersionPage struct {
	V               rules.View
	Faculty         string // the faculty's name, for an override
	Manage, Approve bool
	Editable        bool // a draft the caller may change
	Problems        []rules.Problem
	Earliest        int
	Base            *rules.Rules // the university rules an override sits on (its year)
	Submit          *rulesSubmitForm
	Reject          *rulesRejectForm
	Delete          bool
	Flash, Alert    string
}

type rulesSubmitForm struct {
	Year, Reason string
	Years        []c.Option
	Errs         map[string]string
	Onboarding   bool
}

type rulesRejectForm struct {
	Comment string
	Err     string
}

type rulesSectionPage struct {
	V        rules.View
	Faculty  string
	Section  rules.Section
	Form     rulesSectionForm
	Base     *rules.Rules // the university rules (overrides: the defaults shown beside)
	Letters  []string     // the grades the section can name
	Problems []rules.Problem
	Mark     string
	Tried    *rules.Result
	TryErr   string
	Flash    string
	Alert    string
}

// rulesSectionForm is one section as typed: strings, so a mistake comes back as it was.
type rulesSectionForm struct {
	Override bool // overrides only: set this section for the faculty
	Grades   []gradeRow
	Rounding string
	CA, Exam string
	PassMark string
	Comp     []string
	MinGPA   string
	MaxCour  string
	Decimals string
	GPARound string
	CGPA     string
	Probat   string
	Withdraw string
	Resit    []string
	ReqCA    bool
	Cap      string
	Fee      string
	Mark     string
	Errs     map[string]string
}

type gradeRow struct {
	Letter, Min, Max, Point, EN, FR string
}

type rulesHistoryPage struct {
	Items    []rules.View
	Status   string
	Tabs     []c.Tab
	Faculty  map[uuid.UUID]string
	Manage   bool
	Approve  bool
	NextHref string
}

// ---------- the overview: what is in force (P1-08 overview, empty state, Dean view) ----------

func (h *handlers) rulesOverview(w http.ResponseWriter, r *http.Request) {
	h.renderRules(w, r, http.StatusOK, nil, nil)
}

func (h *handlers) renderRules(w http.ResponseWriter, r *http.Request, status int, df *defaultsForm, of *overrideForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.rules.title")
	q := r.URL.Query()
	p := rulesPage{Manage: h.d.Rules.CanManage(ctx), Approve: h.d.Rules.CanApprove(ctx), Tab: "university"}
	if q.Get("tab") == "faculties" {
		p.Tab = "faculties"
	}
	e, err := h.d.Rules.Effective(ctx, nil, nil)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.InForce, p.Current = e, e.Year
	inForce := len(e.Sources) > 0
	p.Earliest = rules.EarliestYear(e.Year, inForce)
	all, err := h.allRules(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	for i, x := range all {
		if x.FacultyID == nil && (x.Status == rules.StatusDraft || x.Status == rules.StatusPending) {
			p.Open = &all[i]
		}
	}
	// Nothing in force yet and a first change open: that change is the page (P1-08 draft, pending).
	if !inForce && p.Open != nil && p.Tab == "university" {
		redirect(w, r, "/admin/rules/"+p.Open.ID.String())
		return
	}
	if inForce { // every university section names the version in force; it applies from the newest year
		for _, s := range e.Sources {
			p.InForceLabel, p.InForceSince = s.Label, max(p.InForceSince, s.Since)
		}
	}
	units, _ := h.d.Units.Structure(ctx, false)
	p.Overrides = map[rules.Section]int{}
	for _, f := range units.Faculties {
		if f.Status != orgunit.StatusActive {
			continue
		}
		id := f.ID
		fr := facultyRules{ID: id, Name: f.Name(v.Locale)}
		for i, x := range all {
			if x.FacultyID != nil && *x.FacultyID == id {
				fr.Versions = append(fr.Versions, all[i])
				if x.Phase == rules.PhaseInForce {
					fr.InForce = &all[i]
					for _, s := range x.Rules.Present() {
						p.Overrides[s]++
					}
				}
			}
		}
		p.Faculties = append(p.Faculties, fr)
		p.FacultyOptions = append(p.FacultyOptions, c.Option{Value: id.String(), Label: f.Name(v.Locale)})
	}
	switch q.Get("done") {
	case "discarded":
		p.Flash = v.T("web.rules.flash.discarded")
	}
	if p.Manage && !inForce && p.Open == nil {
		p.Defaults = q.Get("defaults") == "1" || df != nil
		if df != nil {
			p.DefaultsForm = *df
		} else {
			p.DefaultsForm = defaultsForm{Year: strconv.Itoa(p.Earliest)}
		}
		p.DefaultsForm.Years = yearOptions(p.Earliest, 3)
		p.DefaultsForm.SendOK = !h.onboarding(ctx)
	}
	if p.Manage && p.Tab == "faculties" && inForce && (q.Get("new") == "1" || of != nil) {
		f := overrideForm{Year: strconv.Itoa(e.Year + 1)}
		if of != nil {
			f = *of
		}
		f.Years = yearOptions(e.Year+1, 3)
		p.NewOverride = &f
	}
	web.Render(w, r, status, v, rulesOverviewView(v, h.academicsShell(r, v, "rules"), p))
}

// allRules is every version the caller may see (approved ones for most; all for the registrar
// and the Vice-Chancellor), newest first.
func (h *handlers) allRules(ctx context.Context) ([]rules.View, error) {
	var out []rules.View
	f := rules.Filter{}
	for {
		page, err := h.d.Rules.List(ctx, f, 100)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextAfter == nil || len(out) >= 1000 {
			return out, nil
		}
		f.After = page.NextAfter
	}
}

func (h *handlers) onboarding(ctx context.Context) bool {
	p, err := h.d.Institution.Get(ctx)
	return err == nil && p.Profile.Status == institution.StatusOnboarding
}

// yearOptions: n academic years from first, "2026/27".
func yearOptions(first, n int) []c.Option {
	out := make([]c.Option, 0, n)
	for y := first; y < first+n; y++ {
		out = append(out, c.Option{Value: strconv.Itoa(y), Label: yearLabel(y)})
	}
	return out
}

// yearLabel names an academic year: 2026 → "2026/27".
func yearLabel(y int) string { return fmt.Sprintf("%d/%02d", y, (y+1)%100) }

// ---------- starting a change ----------

// createRules starts a draft: from the LMD defaults (with "send to the Vice-Chancellor now"),
// blank, a copy of what is in force, or a faculty's blank override.
func (h *handlers) createRules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.rules.title")
	start := r.PostFormValue("start")
	year, yerr := strconv.Atoi(r.PostFormValue("year"))
	var faculty, from *uuid.UUID
	if id, err := uuid.Parse(r.PostFormValue("faculty")); err == nil {
		faculty = &id
	}
	if id, err := uuid.Parse(r.PostFormValue("copy")); err == nil {
		from = &id
	}
	if faculty == nil && r.PostFormValue("scope") == "faculty" { // the override drawer, with no faculty chosen
		h.renderRules(w, r, http.StatusUnprocessableEntity, nil, &overrideForm{Year: r.PostFormValue("year"),
			Errs: map[string]string{"faculty": v.T("web.rules.override.pick")}})
		return
	}
	if yerr != nil {
		year = 0
	}
	x, err := h.d.Rules.Create(ctx, faculty, year, rules.Origin(start), from)
	if err == nil && start == string(rules.OriginDefaults) && r.PostFormValue("send") == "1" {
		x, err = h.d.Rules.Submit(ctx, x.ID, x.Version.Version, v.T("web.rules.defaults.reason"), nil)
		if err != nil { // the draft stays; open it with why it couldn't be sent
			h.renderVersion(w, r, http.StatusUnprocessableEntity, x.ID, nil, nil, message(v.Locale, err))
			return
		}
	}
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", "/admin/rules")
		if faculty != nil {
			h.renderRules(w, r, http.StatusUnprocessableEntity, nil, &overrideForm{Faculty: faculty.String(), Year: r.PostFormValue("year"),
				Alert: message(v.Locale, err)})
			return
		}
		h.renderRules(w, r, http.StatusUnprocessableEntity, &defaultsForm{Year: r.PostFormValue("year"), Send: r.PostFormValue("send") == "1",
			Alert: message(v.Locale, err)}, nil)
		return
	}
	done := "created"
	switch x.Status {
	case rules.StatusPending:
		done = "submitted"
	case rules.StatusApproved:
		done = "approved"
	}
	redirect(w, r, "/admin/rules/"+x.ID.String()+"?done="+done)
}

// ---------- one version (P1-08 draft, pending, approved) ----------

func (h *handlers) rulesVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := h.rulesID(w, r)
	if !ok {
		return
	}
	h.renderVersion(w, r, http.StatusOK, id, nil, nil, "")
}

func (h *handlers) rulesID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) renderVersion(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID, sf *rulesSubmitForm, rf *rulesRejectForm, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.rules.title")
	x, err := h.d.Rules.Get(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p := rulesVersionPage{V: x, Manage: h.d.Rules.CanManage(ctx), Approve: h.d.Rules.CanApprove(ctx), Alert: alert}
	p.Editable = p.Manage && x.Status == rules.StatusDraft
	p.Faculty = h.facultyName(ctx, v, x.FacultyID)
	if x.Status == rules.StatusDraft || x.Status == rules.StatusPending {
		if rep, err := h.d.Rules.Check(ctx, id); err == nil {
			p.Problems, p.Earliest = rep.Problems, rep.Earliest
		}
	}
	if x.FacultyID != nil {
		y := x.FromYear
		if e, err := h.d.Rules.Effective(ctx, nil, &y); err == nil && len(e.Sources) > 0 {
			p.Base = &e.Rules
		}
	}
	q := r.URL.Query()
	switch q.Get("done") {
	case "created":
		p.Flash = v.T("web.rules.flash.created")
	case "saved":
		p.Flash = v.T("web.rules.flash.saved")
	case "submitted":
		p.Flash = v.T("web.rules.flash.submitted")
	case "withdrawn":
		p.Flash = v.T("web.rules.flash.withdrawn")
	case "approved":
		p.Flash = v.T("web.rules.flash.approved")
	case "rejected":
		p.Flash = v.T("web.rules.flash.rejected")
	}
	if p.Editable && (q.Get("submit") == "1" || sf != nil) {
		f := rulesSubmitForm{Year: strconv.Itoa(max(x.FromYear, p.Earliest))}
		if sf != nil {
			f = *sf
		}
		f.Years = yearOptions(p.Earliest, 3)
		f.Onboarding = h.onboarding(ctx)
		p.Submit = &f
	}
	if p.Approve && x.Status == rules.StatusPending && (q.Get("reject") == "1" || rf != nil) {
		p.Reject = &rulesRejectForm{}
		if rf != nil {
			p.Reject = rf
		}
	}
	p.Delete = p.Editable && q.Get("discard") == "1"
	web.Render(w, r, status, v, rulesVersionView(v, h.academicsShell(r, v, "rules"), p))
}

func (h *handlers) facultyName(ctx context.Context, v web.View, id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	if s, err := h.d.Units.Structure(ctx, true); err == nil {
		for _, f := range s.Faculties {
			if f.ID == *id {
				return f.Name(v.Locale)
			}
		}
	}
	return ""
}

// rulesAction runs one decision on a version, then shows it with done, or why not.
func (h *handlers) rulesAction(w http.ResponseWriter, r *http.Request, done string, do func(ctx context.Context, id uuid.UUID, version int) error) {
	id, ok := h.rulesID(w, r)
	if !ok {
		return
	}
	if err := do(r.Context(), id, formVersion(r)); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.rules.title")
		w.Header().Set("HX-Replace-Url", "/admin/rules/"+id.String())
		h.renderVersion(w, r, http.StatusUnprocessableEntity, id, nil, nil, rulesMessage(v, err))
		return
	}
	redirect(w, r, "/admin/rules/"+id.String()+"?done="+done)
}

func (h *handlers) submitRules(w http.ResponseWriter, r *http.Request) {
	id, ok := h.rulesID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.rules.title")
	f := rulesSubmitForm{Year: r.PostFormValue("year"), Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	year, err := strconv.Atoi(f.Year)
	if err != nil {
		f.Errs["year"] = v.T("web.rules.submit.pick_year")
	}
	if f.Reason == "" && !h.onboarding(r.Context()) {
		f.Errs["reason"] = v.T("web.rules.submit.reason_required")
	}
	if len(f.Errs) == 0 {
		x, err := h.d.Rules.Submit(r.Context(), id, formVersion(r), f.Reason, &year)
		if err == nil {
			done := "submitted"
			if x.Status == rules.StatusApproved {
				done = "approved"
			}
			redirect(w, r, "/admin/rules/"+id.String()+"?done="+done)
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		switch errCode(err) {
		case "rules.year_started", "rules.year_taken":
			f.Errs["year"] = rulesMessage(v, err)
		default:
			w.Header().Set("HX-Replace-Url", "/admin/rules/"+id.String())
			h.renderVersion(w, r, http.StatusUnprocessableEntity, id, nil, nil, rulesMessage(v, err))
			return
		}
	}
	w.Header().Set("HX-Replace-Url", "/admin/rules/"+id.String()+"?submit=1")
	h.renderVersion(w, r, http.StatusUnprocessableEntity, id, &f, nil, "")
}

func (h *handlers) withdrawRules(w http.ResponseWriter, r *http.Request) {
	h.rulesAction(w, r, "withdrawn", func(ctx context.Context, id uuid.UUID, version int) error {
		_, err := h.d.Rules.Withdraw(ctx, id, version)
		return err
	})
}

func (h *handlers) approveRules(w http.ResponseWriter, r *http.Request) {
	h.rulesAction(w, r, "approved", func(ctx context.Context, id uuid.UUID, version int) error {
		_, err := h.d.Rules.Approve(ctx, id, version, r.PostFormValue("comment"))
		return err
	})
}

func (h *handlers) rejectRules(w http.ResponseWriter, r *http.Request) {
	id, ok := h.rulesID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.rules.title")
	f := rulesRejectForm{Comment: strings.TrimSpace(r.PostFormValue("comment"))}
	if f.Comment == "" {
		f.Err = v.T("web.rules.reject.comment_required")
	} else {
		_, err := h.d.Rules.Reject(r.Context(), id, formVersion(r), f.Comment)
		if err == nil {
			redirect(w, r, "/admin/rules/"+id.String()+"?done=rejected")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", "/admin/rules/"+id.String())
		h.renderVersion(w, r, http.StatusUnprocessableEntity, id, nil, nil, rulesMessage(v, err))
		return
	}
	w.Header().Set("HX-Replace-Url", "/admin/rules/"+id.String()+"?reject=1")
	h.renderVersion(w, r, http.StatusUnprocessableEntity, id, nil, &f, "")
}

func (h *handlers) deleteRules(w http.ResponseWriter, r *http.Request) {
	id, ok := h.rulesID(w, r)
	if !ok {
		return
	}
	if err := h.d.Rules.Delete(r.Context(), id, formVersion(r)); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.rules.title")
		w.Header().Set("HX-Replace-Url", "/admin/rules/"+id.String())
		h.renderVersion(w, r, http.StatusUnprocessableEntity, id, nil, nil, rulesMessage(v, err))
		return
	}
	redirect(w, r, "/admin/rules?done=discarded")
}

// rulesMessage is the text for a refusal; for failed checks it says to fix what is listed.
func rulesMessage(v web.View, err error) string {
	return message(v.Locale, err)
}

// ---------- a section's editor (P1-08 grade scale editor, validation errors, override drawer) ----------

func (h *handlers) rulesSection(w http.ResponseWriter, r *http.Request) {
	h.renderSection(w, r, http.StatusOK, nil, "")
}

func sectionOf(r *http.Request) (rules.Section, bool) {
	s := rules.Section(r.PathValue("section"))
	return s, slices.Contains(rules.Sections, s)
}

func (h *handlers) renderSection(w http.ResponseWriter, r *http.Request, status int, form *rulesSectionForm, alert string) {
	ctx := r.Context()
	id, ok := h.rulesID(w, r)
	s, okS := sectionOf(r)
	if !ok || !okS {
		if ok {
			web.NotFound(w, r)
		}
		return
	}
	v := web.NewView(r, "web.rules.title")
	x, err := h.d.Rules.Get(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	if !h.d.Rules.CanManage(ctx) || x.Status != rules.StatusDraft || (x.FacultyID != nil && !s.Overridable()) {
		redirect(w, r, "/admin/rules/"+id.String())
		return
	}
	p := rulesSectionPage{V: x, Section: s, Alert: alert, Faculty: h.facultyName(ctx, v, x.FacultyID)}
	scale := x.Rules.Scale
	if x.FacultyID != nil {
		y := x.FromYear
		if e, err := h.d.Rules.Effective(ctx, nil, &y); err == nil && len(e.Sources) > 0 {
			p.Base = &e.Rules
			scale = e.Rules.Scale
		}
	}
	if scale != nil {
		for _, g := range scale.Grades {
			p.Letters = append(p.Letters, g.Letter)
		}
	}
	if form != nil {
		p.Form = *form
	} else {
		p.Form = sectionFormOf(x.Rules, p.Base, s)
		p.Form.Override = x.Rules.Has(s)
	}
	if s == rules.SectionScale { // room to add grades
		want := min(len(p.Form.Grades)+2, rules.MaxGrades)
		for len(p.Form.Grades) < want {
			p.Form.Grades = append(p.Form.Grades, gradeRow{})
		}
	}
	if rep, err := h.d.Rules.Check(ctx, id); err == nil { // all of them: submitting needs none left anywhere
		p.Problems = rep.Problems
	}
	if m := r.URL.Query().Get("mark"); m != "" {
		p.Mark = m
		f, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", "."), 64)
		if err != nil || f < 0 || f > 100 {
			p.TryErr = v.T("web.rules.try.invalid")
		} else if res, err := h.d.Rules.Try(ctx, id, f); err == nil {
			p.Tried = &res
		} else {
			p.TryErr = rulesMessage(v, err)
		}
	}
	if r.URL.Query().Get("done") == "saved" {
		p.Flash = v.T("web.rules.flash.saved")
	}
	web.Render(w, r, status, v, rulesSectionView(v, h.academicsShell(r, v, "rules"), p))
}

// sectionFormOf is a section as the form shows it; an override not set yet starts from the
// university's values.
func sectionFormOf(r rules.Rules, base *rules.Rules, s rules.Section) rulesSectionForm {
	f := rulesSectionForm{Errs: map[string]string{}}
	src := r
	if base != nil && !r.Has(s) {
		src = *base
	}
	if sc := src.Scale; sc != nil {
		f.Rounding = string(sc.Rounding)
		for _, g := range sc.Grades {
			f.Grades = append(f.Grades, gradeRow{Letter: g.Letter, Min: strconv.Itoa(g.Min), Max: strconv.Itoa(g.Max),
				Point: pointText(g.Point), EN: g.RemarkEN, FR: g.RemarkFR})
		}
	} else {
		f.Rounding = string(rules.RoundHalfUp)
	}
	if w := src.Weights; w != nil {
		f.CA, f.Exam = strconv.Itoa(w.CA), strconv.Itoa(w.Exam)
	}
	if p := src.Pass; p != nil {
		f.PassMark, f.Comp, f.MinGPA, f.MaxCour = strconv.Itoa(p.PassMark), p.Compensable, num(p.MinGPA), strconv.Itoa(p.MaxCourses)
	}
	f.Decimals, f.GPARound, f.CGPA = "2", string(rules.RoundHalfUp), string(rules.CGPABestAttempt)
	if st := src.Standing; st != nil {
		f.Decimals, f.GPARound, f.CGPA = strconv.Itoa(st.Decimals), string(st.Rounding), string(st.CGPA)
		f.Probat, f.Withdraw = num(st.ProbationBelow), strconv.Itoa(st.WithdrawAfter)
	}
	f.Mark = string(rules.ResitReplacesExam)
	if x := src.Resits; x != nil {
		f.Resit, f.ReqCA, f.Cap, f.Fee, f.Mark = x.Grades, x.RequireCA, x.Cap, strconv.FormatInt(x.Fee, 10), string(x.Mark)
	}
	return f
}

// num shows a decimal without trailing zeros, with two at most: 2, 3.5, 2.25.
func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// saveSection replaces one section of a draft and comes back to the editor.
func (h *handlers) saveSection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := h.rulesID(w, r)
	s, okS := sectionOf(r)
	if !ok || !okS {
		if ok {
			web.NotFound(w, r)
		}
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.rules.title")
	x, err := h.d.Rules.Get(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	f, sect := readSection(v, s, r.PostForm, x.FacultyID != nil)
	back := "/admin/rules/" + id.String() + "/sections/" + string(s)
	if len(f.Errs) == 0 {
		next := x.Rules
		setSection(&next, s, sect)
		_, err := h.d.Rules.SetRules(ctx, id, formVersion(r), next)
		if err == nil {
			if r.PostFormValue("then") == "submit" {
				redirect(w, r, "/admin/rules/"+id.String()+"?submit=1")
				return
			}
			redirect(w, r, back+"?done=saved")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		w.Header().Set("HX-Replace-Url", back)
		h.renderSection(w, r, http.StatusUnprocessableEntity, &f, invalidRules(v, err))
		return
	}
	w.Header().Set("HX-Replace-Url", back)
	h.renderSection(w, r, http.StatusUnprocessableEntity, &f, v.T("web.rules.fix"))
}

// invalidRules: a value the service refused, said plainly; anything else as its message.
func invalidRules(v web.View, err error) string {
	if errCode(err) == "conflict.bad_request" || errCode(err) == "bad_request" || strings.HasSuffix(errCode(err), "bad_request") {
		return v.T("web.rules.invalid")
	}
	return rulesMessage(v, err)
}

// setSection puts one section in r (nil: not set, for an override going back to the default).
func setSection(r *rules.Rules, s rules.Section, sect any) {
	switch s {
	case rules.SectionScale:
		r.Scale, _ = sect.(*rules.Scale)
	case rules.SectionWeights:
		r.Weights, _ = sect.(*rules.Weights)
	case rules.SectionPass:
		r.Pass, _ = sect.(*rules.Pass)
	case rules.SectionStanding:
		r.Standing, _ = sect.(*rules.Standing)
	case rules.SectionResits:
		r.Resits, _ = sect.(*rules.Resits)
	}
}

// readSection reads one section's form: what was typed (to show again) and the section, or
// field errors for anything that isn't a number.
func readSection(v web.View, s rules.Section, vals url.Values, faculty bool) (rulesSectionForm, any) {
	f := rulesSectionForm{Errs: map[string]string{}, Override: !faculty || vals.Get("override") == "1"}
	intOf := func(key string) int {
		raw := strings.TrimSpace(vals.Get(key))
		n, err := strconv.Atoi(raw)
		if err != nil {
			f.Errs[key] = v.T("web.rules.err.whole")
		}
		return n
	}
	floatOf := func(key string) float64 {
		raw := strings.ReplaceAll(strings.TrimSpace(vals.Get(key)), ",", ".")
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			f.Errs[key] = v.T("web.rules.err.number")
		}
		return n
	}
	var out any
	switch s {
	case rules.SectionScale:
		f.Rounding = vals.Get("rounding")
		sc := &rules.Scale{Rounding: rules.Rounding(f.Rounding)}
		for i := 0; i < rules.MaxGrades+2; i++ {
			k := "g" + strconv.Itoa(i) + "."
			row := gradeRow{Letter: strings.TrimSpace(vals.Get(k + "letter")), Min: vals.Get(k + "min"), Max: vals.Get(k + "max"),
				Point: vals.Get(k + "point"), EN: vals.Get(k + "en"), FR: vals.Get(k + "fr")}
			if !vals.Has(k + "letter") {
				break
			}
			if vals.Get(k+"remove") == "1" || (row.Letter == "" && strings.TrimSpace(row.Min+row.Max+row.Point) == "") {
				continue
			}
			f.Grades = append(f.Grades, row)
			sc.Grades = append(sc.Grades, rules.Grade{Letter: row.Letter, Min: intOf(k + "min"), Max: intOf(k + "max"),
				Point: floatOf(k + "point"), RemarkEN: strings.TrimSpace(row.EN), RemarkFR: strings.TrimSpace(row.FR)})
		}
		out = sc
	case rules.SectionWeights:
		f.CA, f.Exam = vals.Get("ca"), vals.Get("exam")
		out = &rules.Weights{CA: intOf("ca"), Exam: intOf("exam")}
	case rules.SectionPass:
		f.PassMark, f.Comp, f.MinGPA, f.MaxCour = vals.Get("passMark"), vals["comp"], vals.Get("minGpa"), vals.Get("maxCourses")
		out = &rules.Pass{PassMark: intOf("passMark"), Compensable: vals["comp"], MinGPA: floatOf("minGpa"), MaxCourses: intOf("maxCourses")}
	case rules.SectionStanding:
		f.Decimals, f.GPARound, f.CGPA, f.Probat, f.Withdraw = vals.Get("decimals"), vals.Get("gpaRounding"), vals.Get("cgpa"),
			vals.Get("probation"), vals.Get("withdrawAfter")
		out = &rules.Standing{Decimals: intOf("decimals"), Rounding: rules.Rounding(f.GPARound), CGPA: rules.CGPAPolicy(f.CGPA),
			ProbationBelow: floatOf("probation"), WithdrawAfter: intOf("withdrawAfter")}
	case rules.SectionResits:
		f.Resit, f.ReqCA, f.Cap, f.Fee, f.Mark = vals["resit"], vals.Get("requireCa") == "1", vals.Get("cap"), vals.Get("fee"), vals.Get("mark")
		fee := int64(0)
		if strings.TrimSpace(f.Fee) != "" {
			fee = int64(intOf("fee"))
		}
		out = &rules.Resits{Grades: vals["resit"], RequireCA: f.ReqCA, Cap: f.Cap, Fee: fee, Mark: rules.ResitMark(f.Mark)}
	}
	if !f.Override { // an override going back to the university's values
		return f, nil
	}
	return f, out
}

// ---------- the history (P1-08 rules history) ----------

func (h *handlers) rulesHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.rules.title")
	p := rulesHistoryPage{Status: r.URL.Query().Get("status"), Manage: h.d.Rules.CanManage(ctx), Approve: h.d.Rules.CanApprove(ctx),
		Faculty: map[uuid.UUID]string{}}
	all, err := h.allRules(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	pending := 0
	for _, x := range all {
		if x.Status == rules.StatusPending {
			pending++
		}
		if p.Status == "" || string(x.Status) == p.Status {
			p.Items = append(p.Items, x)
		}
	}
	p.Tabs = []c.Tab{{Label: v.T("web.rules.history.all"), Href: "/admin/rules/history", Count: strconv.Itoa(len(all)), Active: p.Status == ""}}
	if p.Manage || p.Approve {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.rules.history.pending"), Href: "/admin/rules/history?status=pending",
			Count: strconv.Itoa(pending), Active: p.Status == "pending"})
	}
	if s, err := h.d.Units.Structure(ctx, true); err == nil {
		for _, f := range s.Faculties {
			p.Faculty[f.ID] = f.Name(v.Locale)
		}
	}
	web.Render(w, r, http.StatusOK, v, rulesHistoryView(v, h.academicsShell(r, v, "rules"), p))
}

// ---------- labels the templates share ----------

// versionName is how a version is named: "v4", or "Draft" / "Waiting" before approval.
func versionName(v web.View, x rules.View) string {
	if l := x.Label(); l != "" {
		return l
	}
	return v.T("web.rules.status." + string(x.Status))
}

// versionStatus is a version's state as a word and a tone.
func versionStatus(v web.View, x rules.View) (string, c.Tone) {
	switch x.Status {
	case rules.StatusDraft:
		if x.Origin == rules.OriginDefaults {
			return v.T("web.rules.status.draft_defaults"), c.Neutral
		}
		return v.T("web.rules.status.draft"), c.Neutral
	case rules.StatusPending:
		return v.T("web.rules.status.pending"), c.Warning
	case rules.StatusRejected:
		return v.T("web.rules.status.rejected"), c.Danger
	}
	switch x.Phase {
	case rules.PhaseScheduled:
		return strconvReplace(v.T("web.rules.phase.scheduled"), "{year}", yearLabel(x.FromYear)), c.Info
	case rules.PhaseSuperseded:
		return v.T("web.rules.phase.superseded"), c.Neutral
	}
	return strconvReplace(v.T("web.rules.phase.in_force"), "{year}", yearLabel(x.FromYear)), c.Success
}

func sectionTitle(v web.View, s rules.Section) string { return v.T("web.rules.section." + string(s)) }

// sectionsText lists sections in words: "Grade scale, Resits".
func sectionsText(v web.View, ss []rules.Section) string {
	parts := make([]string, 0, len(ss))
	for _, s := range ss {
		parts = append(parts, sectionTitle(v, s))
	}
	return strings.Join(parts, ", ")
}

// problemText says one problem in words, with its marks or grades.
func problemText(v web.View, p rules.Problem) string {
	repl := []string{}
	for k, val := range p.Params {
		s := fmt.Sprint(val)
		if l, ok := val.([]string); ok {
			s = strings.Join(l, v.T("web.and"))
		}
		if k == "year" {
			if y, ok := val.(int); ok {
				s = yearLabel(y)
			}
		}
		repl = append(repl, "{"+k+"}", s)
	}
	code := p.Code
	if from, to := p.Params["from"], p.Params["to"]; from != nil && from == to { // one mark: "Gap: mark 55 …"
		code += "_one"
	}
	text := v.T("web.rules.problem." + code)
	if p.Code == "section.missing" {
		text = strconvReplace(text, "{section}", sectionTitle(v, p.Section))
	}
	return strconvReplace(text, repl...)
}

// gradeTone colours a grade chip: passing with 3 points or more, passing, compensable, failing.
func gradeTone(g rules.Grade, r rules.Rules) string {
	if r.Pass == nil {
		return "stone"
	}
	switch {
	case g.Min >= r.Pass.PassMark && g.Point >= 3:
		return "sage"
	case g.Min >= r.Pass.PassMark:
		return "stone"
	case slices.Contains(r.Pass.Compensable, g.Letter):
		return "peach"
	}
	return "rose"
}

// gradeOf is the grade a mark starts, for "50 (grade C)".
func gradeOf(r rules.Rules, mark int) string {
	if r.Scale == nil {
		return ""
	}
	for _, g := range r.Scale.Grades {
		if g.Min == mark {
			return g.Letter
		}
	}
	return ""
}

// lettersRange: "D and D+ (40–49)".
func lettersRange(v web.View, r rules.Rules, letters []string) string {
	if len(letters) == 0 {
		return v.T("web.rules.none")
	}
	lo, hi := 101, -1
	if r.Scale != nil {
		for _, g := range r.Scale.Grades {
			if slices.Contains(letters, g.Letter) {
				lo, hi = min(lo, g.Min), max(hi, g.Max)
			}
		}
	}
	text := listText(v, letters)
	if hi >= 0 {
		text += " (" + strconv.Itoa(lo) + "–" + strconv.Itoa(hi) + ")"
	}
	return text
}

// listText joins with commas and a last "and" / "or" word: "D+, D and F".
func listText(v web.View, items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + v.T("web.and") + items[len(items)-1]
}

func roundingText(v web.View, r rules.Rounding) string { return v.T("web.rules.rounding." + string(r)) }

func percent(n int) string { return strconv.Itoa(n) + "%" }

func xafPer(v web.View, fee int64) string {
	if fee == 0 {
		return v.T("web.rules.resits.free")
	}
	return strconvReplace(v.T("web.rules.resits.fee_per"), "{fee}", dash.Number(v, fee)+" XAF")
}

// ---------- what the templates compute ----------

func sectionIcon(s rules.Section) c.IconName {
	switch s {
	case rules.SectionScale:
		return c.IconChart
	case rules.SectionWeights:
		return c.IconUpDown
	case rules.SectionPass:
		return c.IconCheck
	case rules.SectionStanding:
		return c.IconArrowUp
	}
	return c.IconClock
}

// sectionSub is the line under a card's title.
func sectionSub(v web.View, r rules.Rules, s rules.Section) string {
	if s == rules.SectionScale && r.Scale != nil && len(r.Scale.Grades) > 0 {
		return strconvReplace(v.T("web.rules.scale.sub"), "{n}", strconv.Itoa(len(r.Scale.Grades)),
			"{max}", pointText(r.Scale.Grades[0].Point), "{rounding}", roundingText(v, r.Scale.Rounding))
	}
	return v.T("web.rules.sub." + string(s))
}

// pointText: grade points with one decimal at least: 4.0, 3.5, 2.25.
func pointText(f float64) string {
	if f == float64(int(f)) {
		return strconv.FormatFloat(f, 'f', 1, 64)
	}
	return num(f)
}

// gpaText: a GPA with two decimals: 2.00.
func gpaText(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

// orList: "D+, D or F".
func orList(v web.View, items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + v.T("web.rules.or") + items[len(items)-1]
}

// capMark is the lowest mark of the resit cap's grade; -1 if it isn't in the scale.
func capMark(r rules.Rules) int {
	if r.Scale == nil || r.Resits == nil {
		return -1
	}
	for _, g := range r.Scale.Grades {
		if g.Letter == r.Resits.Cap {
			return g.Min
		}
	}
	return -1
}

func overrideCount(p rulesPage) int {
	n := 0
	for _, f := range p.Faculties {
		if f.InForce != nil {
			n++
		}
	}
	return n
}

// overviewMeta: every section, from the year it has applied, with the faculties overriding it.
func overviewMeta(p rulesPage) cardsMeta {
	m := cardsMeta{Shown: rules.Sections, From: map[rules.Section]int{}, Overrides: p.Overrides}
	for s, src := range p.InForce.Sources {
		m.From[s] = src.Since
	}
	return m
}

func versionHref(p rulesVersionPage, extra string) string {
	return "/admin/rules/" + p.V.ID.String() + extra
}

func versionTitle(v web.View, p rulesVersionPage) string {
	if p.V.FacultyID != nil {
		return v.T("web.rules.override.title")
	}
	return v.T("web.rules.title")
}

// versionRules is what a version's cards show: an override's sections over the university's.
func versionRules(p rulesVersionPage) rules.Rules {
	if p.V.FacultyID != nil && p.Base != nil {
		return rules.Merge(*p.Base, p.V.Rules)
	}
	return p.V.Rules
}

// versionMeta: a university version shows every section; an override the three a faculty may
// set, marking those that follow the university. A draft's cards have Edit.
func versionMeta(p rulesVersionPage) cardsMeta {
	m := cardsMeta{Shown: rules.Sections, From: map[rules.Section]int{}, Edit: map[rules.Section]string{},
		Default: map[rules.Section]bool{}, Locked: p.Manage && p.V.Status == rules.StatusPending}
	if p.V.FacultyID != nil {
		m.Shown = []rules.Section{rules.SectionWeights, rules.SectionPass, rules.SectionResits}
	}
	for _, s := range m.Shown {
		if p.V.FacultyID != nil && !p.V.Rules.Has(s) {
			m.Default[s] = true
		} else {
			m.From[s] = p.V.FromYear
		}
		if p.Editable {
			m.Edit[s] = versionHref(p, "/sections/"+string(s))
		}
	}
	return m
}

func versionFoot(v web.View, p rulesVersionPage) string {
	switch {
	case p.V.Status == rules.StatusPending && p.Manage:
		return v.T("web.rules.foot.pending")
	case p.V.Status == rules.StatusDraft:
		return v.T("web.rules.foot.draft")
	case p.V.FacultyID != nil:
		return v.T("web.rules.foot.override")
	}
	return v.T("web.rules.owner")
}

func draftTitle(v web.View, p rulesVersionPage) string {
	key := "web.rules.draft.title"
	if p.V.Origin == rules.OriginDefaults {
		key = "web.rules.draft.title_defaults"
	}
	return strconvReplace(v.T(key), "{year}", yearLabel(p.V.FromYear))
}

func pendingBody(v web.View, p rulesVersionPage) string {
	body := v.T("web.rules.pending.body")
	if p.V.ProposedAt != nil {
		body = strconvReplace(v.T("web.rules.pending.sent"), "{date}", dash.ShortDate(v, *p.V.ProposedAt)) + " " + body
	}
	if p.V.Reason != "" {
		body += " " + strconvReplace(v.T("web.rules.pending.reason"), "{reason}", p.V.Reason)
	}
	return body
}

func submitBody(v web.View, p rulesVersionPage) string {
	if p.Submit != nil && p.Submit.Onboarding {
		return v.T("web.rules.submit.body_onboarding")
	}
	return v.T("web.rules.submit.body")
}

func submitLabel(v web.View, p rulesVersionPage) string {
	if p.Submit != nil && p.Submit.Onboarding {
		return v.T("web.rules.submit.approve_now")
	}
	return v.T("web.rules.submit")
}

func triedTone(t *rules.Result) string {
	switch {
	case t.Grade == nil || t.Outcome == rules.OutcomeFailed:
		return "danger"
	case t.Outcome == rules.OutcomeCompensable:
		return "warning"
	}
	return "success"
}

func triedGrade(v web.View, t *rules.Result) string {
	if t.Grade == nil {
		return v.T("web.rules.try.no_grade")
	}
	return t.Grade.Letter
}

// triedText says what the mark gives: "55 is C+ (2.5, Fairly good): passed."
func triedText(v web.View, t *rules.Result) string {
	if t.Grade == nil {
		return strconvReplace(v.T("web.rules.try.gap"), "{mark}", strconv.Itoa(t.Rounded))
	}
	remark := t.Grade.RemarkEN
	if v.Locale == "fr" && t.Grade.RemarkFR != "" {
		remark = t.Grade.RemarkFR
	}
	text := strconvReplace(v.T("web.rules.try.result"), "{mark}", strconv.Itoa(t.Rounded), "{grade}", t.Grade.Letter,
		"{point}", pointText(t.Grade.Point), "{remark}", remark)
	if t.Outcome != "" {
		text += " " + v.T("web.rules.try.outcome."+string(t.Outcome))
	}
	if t.Resit {
		text += " " + v.T("web.rules.try.resit")
	}
	return text
}

func roundingOptions(v web.View) []c.Option {
	return []c.Option{{Value: string(rules.RoundHalfUp), Label: roundingText(v, rules.RoundHalfUp)},
		{Value: string(rules.RoundTruncate), Label: roundingText(v, rules.RoundTruncate)}}
}

// gradeCol is a grade input's column key: letter, min, max, point, remark_en, remark_fr.
func gradeCol(key string) string {
	switch key {
	case "en":
		return "remark_en"
	case "fr":
		return "remark_fr"
	}
	return key
}

func capOptions(v web.View, letters []string) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.rules.resits.no_cap")}}
	for _, l := range letters {
		out = append(out, c.Option{Value: l, Label: l})
	}
	return out
}

func versionLabelOrDash(x rules.View) string {
	if l := x.Label(); l != "" {
		return l
	}
	return "—"
}

// changeTitle names a change by what it changes: "Grade scale, Resits".
func changeTitle(v web.View, x rules.View) string {
	if len(x.Changes) == 0 {
		return v.T("web.rules.history.no_change")
	}
	if x.FacultyID == nil && len(x.Changes) == len(rules.Sections) {
		return v.T("web.rules.history.all_sections")
	}
	return sectionsText(v, x.Changes)
}

func scopeText(v web.View, p rulesHistoryPage, x rules.View) string {
	if x.FacultyID == nil {
		return v.T("web.rules.tab.university")
	}
	return p.Faculty[*x.FacultyID]
}

// rulesHref is the Academic rules page, or "" (greyed) where the app is built without them (tests).
func rulesHref(h *handlers) string {
	if h.d.Rules == nil {
		return ""
	}
	return "/admin/rules"
}
