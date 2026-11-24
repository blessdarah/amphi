package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/programme"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
)

// The intake set-up wizard (Paper P3-12 · Intake setup): 1 Dates, 2 Programmes & capacity,
// 3 Application fee, 4 Documents, 5 Form fields, 6 Review and open. Step 1 creates the draft;
// every later step saves it as it goes (Save draft, Continue). Form fields (step 5) aren't in
// the core yet: the step shows greyed as not available, and Continue goes from 4 to 6.

const (
	stepDates     = 1
	stepProgs     = 2
	stepFees      = 3
	stepDocs      = 4
	stepFields    = 5 // not built in the core yet
	stepReview    = 6
	extraDocRows  = 3
	maxIntakeRows = 500
)

// setupPage is one step of the wizard. In is nil while the intake doesn't exist yet (step 1 of
// a new one).
type setupPage struct {
	In      *admission.IntakeView
	Step    int
	Form    intakeForm
	Progs   []intakeProgRow
	Docs    []docRow
	Years   []c.Option
	Alert   string
	Notice  string
	Discard bool
}

// intakeForm is steps 1 and 3 as typed: strings, so a mistake comes back as it was.
type intakeForm struct {
	Code, NameEN, NameFR, Year                 string
	Opens, Closes, ListDue, Letters, Accept    string
	MaxChoices, WaitlistHours, FormFee, AccFee string
	Errs                                       map[string]string
}

// intakeProgRow is one programme of step 2: in the intake or not, its route, places and requirement.
type intakeProgRow struct {
	ID           uuid.UUID
	Name, Code   string
	On           bool
	Route        string
	Places       string
	ReqEN, ReqFR string
	Err          string
}

// docRow is one document of step 4.
type docRow struct {
	Key, EN, FR string
	Required    bool
	Err         bool
}

func setupHref(id uuid.UUID, step int) string {
	return intakePath(id, "/setup?step=", strconv.Itoa(step))
}

func nextStep(step int) int {
	if step == stepDocs {
		return stepReview
	}
	return min(step+1, stepReview)
}

func prevStep(step int) int {
	if step == stepReview {
		return stepDocs
	}
	return max(step-1, stepDates)
}

func intakeFormOf(in admission.Intake) intakeForm {
	return intakeForm{Code: in.Code, NameEN: in.NameEN, NameFR: in.NameFR, Year: in.AcademicYearID.String(),
		Opens: in.OpensOn.Format(time.DateOnly), Closes: in.ClosesOn.Format(time.DateOnly), ListDue: in.ListDueOn.Format(time.DateOnly),
		Letters: in.LettersBy.Format(time.DateOnly), Accept: in.AcceptBy.Format(time.DateOnly),
		MaxChoices: strconv.Itoa(in.MaxChoices), WaitlistHours: strconv.Itoa(in.WaitlistHours),
		FormFee: strconv.FormatInt(int64(in.FormFee), 10), AccFee: strconv.FormatInt(int64(in.AcceptanceFee), 10), Errs: map[string]string{}}
}

// readForm reads steps 1 (dates) and 3 (fees) over what the intake has: fields not posted keep
// the intake's values.
func readForm(r *http.Request, base intakeForm) intakeForm {
	f := base
	if f.Errs == nil {
		f.Errs = map[string]string{}
	}
	set := func(dst *string, key string) {
		if _, ok := r.PostForm[key]; ok {
			*dst = strings.TrimSpace(r.PostForm.Get(key))
		}
	}
	set(&f.Code, "code")
	set(&f.NameEN, "nameEn")
	set(&f.NameFR, "nameFr")
	set(&f.Year, "year")
	set(&f.Opens, "opensOn")
	set(&f.Closes, "closesOn")
	set(&f.ListDue, "listDueOn")
	set(&f.Letters, "lettersBy")
	set(&f.Accept, "acceptBy")
	set(&f.MaxChoices, "maxChoices")
	set(&f.WaitlistHours, "waitlistHours")
	set(&f.FormFee, "formFee")
	set(&f.AccFee, "acceptanceFee")
	return f
}

// input turns the form into the core's input; what can't be read is marked on the form.
func (f *intakeForm) input(v web.View) (admission.IntakeInput, bool) {
	var in admission.IntakeInput
	in.Code, in.NameEN, in.NameFR = f.Code, f.NameEN, f.NameFR
	if id, err := uuid.Parse(f.Year); err == nil {
		in.AcademicYearID = id
	} else {
		f.Errs["academicYearId"] = v.T("web.admissions.invalid.academicYearId")
	}
	for _, d := range []struct {
		val   string
		field string
		dst   *time.Time
	}{{f.Opens, "opensOn", &in.OpensOn}, {f.Closes, "closesOn", &in.ClosesOn}, {f.ListDue, "listDueOn", &in.ListDueOn},
		{f.Letters, "lettersBy", &in.LettersBy}, {f.Accept, "acceptBy", &in.AcceptBy}} {
		t, ok := dayOf(d.val)
		if !ok {
			f.Errs[d.field] = v.T("web.admissions.invalid.date")
			continue
		}
		*d.dst = t
	}
	whole := func(s, field string, dst *int) {
		if s == "" {
			return
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			f.Errs[field] = v.T("web.admissions.invalid.whole")
			return
		}
		*dst = n
	}
	whole(f.MaxChoices, "maxChoices", &in.MaxChoices)
	whole(f.WaitlistHours, "waitlistHours", &in.WaitlistHours)
	fee := func(s, field string, dst *money.XAF) {
		if s == "" {
			return
		}
		n, ok := amountOf(s)
		if !ok {
			f.Errs[field] = v.T("web.admissions.invalid.amount")
			return
		}
		*dst = n
	}
	fee(f.FormFee, "formFee", &in.FormFee)
	fee(f.AccFee, "acceptanceFee", &in.AcceptanceFee)
	return in, len(f.Errs) == 0
}

// fail marks the field the core's error is about, or returns the error as an alert.
func (f *intakeForm) fail(v web.View, err error) string {
	field := admField(err)
	switch field {
	case "code", "nameEn", "nameFr", "academicYearId", "opensOn", "closesOn", "listDueOn", "lettersBy", "acceptBy",
		"maxChoices", "waitlistHours", "formFee", "acceptanceFee":
		f.Errs[field] = admErr(v, err)
		return ""
	}
	return admErr(v, err)
}

// ---------- pages ----------

func (h *handlers) newIntake(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.d.Admissions.CanManageIntakes(ctx) {
		h.admProblem(w, r, admission.ErrPersonalData)
		return
	}
	f := intakeForm{MaxChoices: strconv.Itoa(admission.DefaultMaxChoices), WaitlistHours: strconv.Itoa(admission.DefaultWaitlistHours),
		FormFee: "0", AccFee: "0", Errs: map[string]string{}}
	h.renderSetup(w, r, http.StatusOK, nil, stepDates, &setupPage{Form: f}, "")
}

func (h *handlers) createIntake(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.setup.title")
	_ = r.ParseForm()
	f := readForm(r, intakeForm{Errs: map[string]string{}})
	in, ok := f.input(v)
	alert := ""
	if ok {
		created, err := h.d.Admissions.CreateIntake(ctx, in)
		if err == nil {
			redirect(w, r, setupHref(created.ID, stepProgs))
			return
		}
		if denied(err) {
			h.admProblem(w, r, err)
			return
		}
		alert = f.fail(v, err)
	}
	h.renderSetup(w, r, http.StatusUnprocessableEntity, nil, stepDates, &setupPage{Form: f}, alert)
}

func (h *handlers) intakeSetup(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	step, _ := strconv.Atoi(r.URL.Query().Get("step"))
	if step < stepDates || step > stepReview || step == stepFields {
		step = stepDates
	}
	if in.Status != admission.IntakeDraft && step != stepDates { // once open, only the dates move
		redirect(w, r, intakePath(in.ID))
		return
	}
	h.renderSetup(w, r, http.StatusOK, &in, step, nil, "")
}

// renderSetup shows a step; p carries what was posted when it comes back with mistakes.
func (h *handlers) renderSetup(w http.ResponseWriter, r *http.Request, status int, in *admission.IntakeView, step int, p *setupPage, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.setup.title")
	if !h.d.Admissions.CanManageIntakes(ctx) {
		h.admProblem(w, r, admission.ErrPersonalData)
		return
	}
	if p == nil {
		p = &setupPage{}
		if in != nil {
			p.Form = intakeFormOf(in.Intake)
		}
	}
	p.In, p.Step, p.Alert = in, step, alert
	q := r.URL.Query()
	p.Notice = admNotice(v, q.Get("done"), "")
	p.Discard = in != nil && in.Status == admission.IntakeDraft && q.Get("discard") == "1"
	switch step {
	case stepDates:
		p.Years = h.yearOptions(ctx)
	case stepProgs:
		if p.Progs == nil {
			p.Progs = h.progRows(ctx, v, *in)
		}
	case stepDocs:
		if p.Docs == nil {
			for _, d := range in.Documents {
				p.Docs = append(p.Docs, docRow{Key: d.Key, EN: d.LabelEN, FR: d.LabelFR, Required: d.Required})
			}
			for range extraDocRows {
				p.Docs = append(p.Docs, docRow{Required: true})
			}
		}
	}
	web.Render(w, r, status, v, setupView(v, h.studentsShell(r, v, "admissions"), *p))
}

// yearOptions are the academic years an intake may be for (the drafts too: next year's calendar
// is often still a draft when admissions open).
func (h *handlers) yearOptions(ctx context.Context) []c.Option {
	years, err := h.d.Calendar.ListYears(ctx, nil)
	if err != nil {
		return nil
	}
	out := make([]c.Option, 0, len(years))
	for _, y := range years {
		if y.Status == calendar.YearClosed {
			continue
		}
		out = append(out, c.Option{Value: y.ID.String(), Label: y.Code})
	}
	return out
}

// progRows are the active programmes, those of the intake first, with what the intake sets.
func (h *handlers) progRows(ctx context.Context, v web.View, in admission.IntakeView) []intakeProgRow {
	var out []intakeProgRow
	seen := map[uuid.UUID]bool{}
	for _, p := range in.Programmes {
		info := in.Info[p.ProgrammeID]
		out = append(out, intakeProgRow{ID: p.ProgrammeID, Name: programmeName(v, info), Code: info.Code, On: true, Route: string(p.Route),
			Places: strconv.Itoa(p.Places), ReqEN: p.RequirementEN, ReqFR: p.RequirementFR})
		seen[p.ProgrammeID] = true
	}
	active := programme.StatusActive
	page, err := h.d.Programmes.List(ctx, programme.Filter{Status: &active}, maxIntakeRows)
	if err != nil {
		return out
	}
	var rest []intakeProgRow
	for _, p := range page.Items {
		if seen[p.ID] {
			continue
		}
		rest = append(rest, intakeProgRow{ID: p.ID, Name: p.Name(v.Locale), Code: p.Code, Route: string(admission.RouteOnFile)})
	}
	slices.SortFunc(rest, func(a, b intakeProgRow) int { return strings.Compare(a.Code, b.Code) })
	return append(out, rest...)
}

// saveIntakeSetup saves the step posted, then stays (do=save) or goes on (do=next).
func (h *handlers) saveIntakeSetup(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.setup.title")
	_ = r.ParseForm()
	step, _ := strconv.Atoi(r.PostForm.Get("step"))
	version, _ := strconv.Atoi(r.PostForm.Get("version"))
	p := &setupPage{Form: intakeFormOf(in.Intake)}
	var err error
	switch step {
	case stepDates, stepFees:
		p.Form = readForm(r, p.Form)
		input, ok := p.Form.input(v)
		if !ok {
			h.failSetup(w, r, &in, step, p, "")
			return
		}
		_, err = h.d.Admissions.UpdateIntake(ctx, in.ID, version, input)
		if err != nil && !denied(err) {
			alert := p.Form.fail(v, err)
			h.failSetup(w, r, &in, step, p, alert)
			return
		}
	case stepProgs:
		var ps []admission.IntakeProgramme
		p.Progs, ps = readProgs(v, r, h.progRows(ctx, v, in))
		if ps == nil {
			h.failSetup(w, r, &in, step, p, v.T("web.admissions.setup.fix_rows"))
			return
		}
		_, err = h.d.Admissions.SetProgrammes(ctx, in.ID, version, ps)
		if err != nil && !denied(err) {
			markProgs(v, p.Progs, err)
			h.failSetup(w, r, &in, step, p, admErr(v, err))
			return
		}
	case stepDocs:
		var ds []admission.DocumentSpec
		p.Docs, ds = readDocs(r)
		_, err = h.d.Admissions.SetDocuments(ctx, in.ID, version, ds)
		if err != nil && !denied(err) {
			markDocs(p.Docs, err)
			h.failSetup(w, r, &in, step, p, admErr(v, err))
			return
		}
	default:
		redirect(w, r, setupHref(in.ID, stepReview))
		return
	}
	if err != nil {
		h.admProblem(w, r, err)
		return
	}
	if r.PostForm.Get("do") == "next" {
		redirect(w, r, setupHref(in.ID, nextStep(step)))
		return
	}
	redirect(w, r, setupHref(in.ID, step)+"&done=saved")
}

func (h *handlers) failSetup(w http.ResponseWriter, r *http.Request, in *admission.IntakeView, step int, p *setupPage, alert string) {
	w.Header().Set("HX-Replace-Url", setupHref(in.ID, step))
	r.URL.RawQuery = "step=" + strconv.Itoa(step)
	h.renderSetup(w, r, http.StatusUnprocessableEntity, in, step, p, alert)
}

// readProgs reads step 2: the rows ticked, as the core's programmes. It returns nil programmes
// when a row can't be read (its places aren't a whole number), with the row marked.
func readProgs(v web.View, r *http.Request, rows []intakeProgRow) ([]intakeProgRow, []admission.IntakeProgramme) {
	ps := []admission.IntakeProgramme{}
	bad := false
	for i := range rows {
		row := &rows[i]
		k := row.ID.String() + "."
		row.On = r.PostForm.Get(k+"on") != ""
		row.Route = strings.TrimSpace(r.PostForm.Get(k + "route"))
		row.Places = strings.TrimSpace(r.PostForm.Get(k + "places"))
		row.ReqEN = strings.TrimSpace(r.PostForm.Get(k + "reqEn"))
		row.ReqFR = strings.TrimSpace(r.PostForm.Get(k + "reqFr"))
		row.Err = ""
		if !row.On {
			continue
		}
		n, err := strconv.Atoi(row.Places)
		if err != nil {
			row.Err = v.T("web.admissions.invalid.places_whole")
			bad = true
			continue
		}
		ps = append(ps, admission.IntakeProgramme{ProgrammeID: row.ID, Places: n, Route: admission.Route(row.Route),
			RequirementEN: row.ReqEN, RequirementFR: row.ReqFR})
	}
	// Ticked rows first, as the intake will list them.
	slices.SortStableFunc(rows, func(a, b intakeProgRow) int {
		switch {
		case a.On == b.On:
			return 0
		case a.On:
			return -1
		}
		return 1
	})
	if bad {
		return rows, nil
	}
	return rows, ps
}

// markProgs puts the core's rule on the rows that break it.
func markProgs(v web.View, rows []intakeProgRow, err error) {
	field := admField(err)
	for i := range rows {
		row := &rows[i]
		if !row.On {
			continue
		}
		n, _ := strconv.Atoi(row.Places)
		switch {
		case field == "places" && n <= 0:
			row.Err = admErr(v, err)
		case field == "route" && !admission.Route(row.Route).Valid():
			row.Err = admErr(v, err)
		case field == "requirement" && (len(row.ReqEN) > 500 || len(row.ReqFR) > 500):
			row.Err = admErr(v, err)
		}
	}
}

// readDocs reads step 4: each row with a key (a row left blank is dropped; clearing a key removes
// the document).
func readDocs(r *http.Request) ([]docRow, []admission.DocumentSpec) {
	var rows []docRow
	ds := []admission.DocumentSpec{}
	for i := range 40 {
		k := "d" + strconv.Itoa(i) + "."
		if _, ok := r.PostForm[k+"key"]; !ok {
			break
		}
		row := docRow{Key: strings.TrimSpace(r.PostForm.Get(k + "key")), EN: strings.TrimSpace(r.PostForm.Get(k + "en")),
			FR: strings.TrimSpace(r.PostForm.Get(k + "fr")), Required: r.PostForm.Get(k+"required") != ""}
		if row.Key == "" && row.EN == "" && row.FR == "" {
			continue
		}
		rows = append(rows, row)
		ds = append(ds, admission.DocumentSpec{Key: row.Key, LabelEN: row.EN, LabelFR: row.FR, Required: row.Required})
	}
	for range extraDocRows {
		rows = append(rows, docRow{Required: true})
	}
	return rows, ds
}

func markDocs(rows []docRow, err error) {
	field := admField(err)
	seen := map[string]bool{}
	for i := range rows {
		row := &rows[i]
		if row.Key == "" && row.EN == "" && row.FR == "" {
			continue
		}
		switch field {
		case "key":
			row.Err = !docKey(row.Key) || seen[row.Key]
		case "label":
			row.Err = row.EN == "" || row.FR == "" || len(row.EN) > 120 || len(row.FR) > 120
		}
		seen[row.Key] = true
	}
}

// docKey is the shape of a document key (lower-case letters, digits and _, from a letter), to
// point at the row the core refused.
func docKey(k string) bool {
	if k == "" || len(k) > 40 || k[0] < 'a' || k[0] > 'z' {
		return false
	}
	for _, r := range k {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

// ---------- the stepper ----------

func setupSteps(v web.View, p setupPage) []c.Step {
	in := p.In
	sub := func(key string) string { return v.T("web.admissions.setup.step" + key + "_sub") }
	steps := []c.Step{
		{Number: stepDates, Title: v.T("web.admissions.setup.step1"), Sub: sub("1")},
		{Number: stepProgs, Title: v.T("web.admissions.setup.step2"), Sub: sub("2")},
		{Number: stepFees, Title: v.T("web.admissions.setup.step3"), Sub: sub("3")},
		{Number: stepDocs, Title: v.T("web.admissions.setup.step4"), Sub: sub("4")},
		{Number: stepFields, Title: v.T("web.admissions.setup.step5"), Sub: v.T("web.admissions.setup.not_yet")},
		{Number: stepReview, Title: v.T("web.admissions.setup.step6"), Sub: sub("6")},
	}
	for i := range steps {
		s := &steps[i]
		s.State = c.StepTodo
		if in == nil || s.Number == stepFields {
			if s.Number == p.Step {
				s.State = c.StepCurrent
			}
			continue
		}
		s.Href = setupHref(in.ID, s.Number)
		switch s.Number {
		case stepDates:
			s.State, s.Sub = c.StepDone, dateRange(v, in.OpensOn, in.ClosesOn)
		case stepProgs:
			if len(in.Programmes) > 0 {
				s.State = c.StepDone
				s.Sub = strconvReplace(v.T("web.admissions.setup.progs_summary"), "{n}", strconv.Itoa(len(in.Programmes)), "{places}", strconv.Itoa(places(in.Intake)))
			}
		case stepFees:
			if !in.FormFee.IsZero() || !in.AcceptanceFee.IsZero() {
				s.State, s.Sub = c.StepDone, xaf(v, in.FormFee)
			}
		case stepDocs:
			if len(in.Documents) > 0 {
				req := 0
				for _, d := range in.Documents {
					if d.Required {
						req++
					}
				}
				s.State = c.StepDone
				s.Sub = strconvReplace(v.T("web.admissions.setup.docs_summary"), "{required}", strconv.Itoa(req), "{optional}", strconv.Itoa(len(in.Documents)-req))
			}
		}
		if s.Number == p.Step {
			s.State = c.StepCurrent
			if p.Alert != "" || hasErrs(p) {
				s.State = c.StepError
				s.Sub = v.T("web.admissions.setup.fix")
			}
		}
	}
	return steps
}

func hasErrs(p setupPage) bool {
	if len(p.Form.Errs) > 0 {
		return true
	}
	for _, r := range p.Progs {
		if r.Err != "" {
			return true
		}
	}
	return false
}

// blockers are what stops the intake opening, as the review step shows them.
func blockers(v web.View, in admission.IntakeView) []string {
	var out []string
	if len(in.Programmes) == 0 {
		out = append(out, v.T("admission.no_programmes"))
	}
	return out
}

func routeOptions(v web.View) []c.Option {
	return []c.Option{{Value: string(admission.RouteOnFile), Label: routeText(v, admission.RouteOnFile)},
		{Value: string(admission.RouteConcours), Label: routeText(v, admission.RouteConcours)},
		{Value: string(admission.RouteOnFileInterview), Label: routeText(v, admission.RouteOnFileInterview)}}
}

func choiceOptions() []c.Option {
	return []c.Option{{Value: "1", Label: "1"}, {Value: "2", Label: "2"}, {Value: "3", Label: "3"}}
}

func totalPlaces(rows []intakeProgRow) int {
	n := 0
	for _, r := range rows {
		if r.On {
			if k, err := strconv.Atoi(r.Places); err == nil && k > 0 {
				n += k
			}
		}
	}
	return n
}

// ---------- the form preview (Paper P3-12 · Application form preview, read-only) ----------

type formPreviewPage struct {
	In   admission.IntakeView
	Lang string // en, fr
}

func (h *handlers) intakePreview(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.admissions.preview.title")
	p := formPreviewPage{In: in, Lang: v.Locale}
	if l := r.URL.Query().Get("lang"); l == "en" || l == "fr" {
		p.Lang = l
	}
	web.Render(w, r, http.StatusOK, v, previewView(v, h.studentsShell(r, v, "admissions"), p))
}

func (p formPreviewPage) doc(d admission.DocumentSpec) string {
	if p.Lang == "fr" {
		return d.LabelFR
	}
	return d.LabelEN
}

func (p formPreviewPage) prog(id uuid.UUID) string {
	info := p.In.Info[id]
	if p.Lang == "fr" {
		return info.NameFR
	}
	return info.NameEN
}

func (p formPreviewPage) req(ip admission.IntakeProgramme) string {
	if p.Lang == "fr" {
		return ip.RequirementFR
	}
	return ip.RequirementEN
}

func (p formPreviewPage) name() string {
	if p.Lang == "fr" {
		return p.In.NameFR
	}
	return p.In.NameEN
}

// xafIn is an amount in a given language (the preview's).
func xafIn(lang string, n int64) string { return xaf(web.View{Locale: lang}, money.XAF(n)) }
