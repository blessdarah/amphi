package applicant

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/files"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// AP-03 · the application form (Paper P1): five steps (personal details, programme choice, exam
// results, documents, review and submit), each saved on its own. Only a draft changes, and only
// while its intake takes applications; anything else goes to the application's status page.

type draftStep struct {
	key  string // personal, choices, exam, documents, review
	done bool
}

func (s draftStep) href(id uuid.UUID) string {
	return "/apply/applications/" + id.String() + "/" + s.key
}

func draftSteps(a admission.MyApplication) []draftStep {
	docsDone := !slices.ContainsFunc(a.Missing, func(m string) bool { return strings.HasPrefix(m, "document:") })
	return []draftStep{
		{"personal", !slices.Contains(a.Missing, "personal")},
		{"choices", len(a.Choices) > 0},
		{"exam", a.Exam != nil},
		{"documents", docsDone},
		{"review", false},
	}
}

// appHead is what every page of one application shows at the top.
type appHead struct {
	ID, Number, Programme, Intake string
	Version                       int
	Closes, DaysLeft              string
	FormFee                       string
	FreeForm                      bool
}

func (h *handlers) head(v web.View, r *http.Request, m admission.MyApplication) appHead {
	hd := appHead{ID: m.ID.String(), Number: m.Number, Intake: intakeName(v, m.Intake.Intake), Version: m.Version,
		Closes: day(v, m.Intake.ClosesOn), FormFee: xaf(v, m.Intake.FormFee), FreeForm: m.Intake.FormFee.IsZero()}
	hd.DaysLeft = count(v, "web.apply.days_left", max(dash.DaysLeft(h.today(r), m.Intake.ClosesOn), 0))
	if len(m.Choices) > 0 {
		hd.Programme, _ = programmeName(v, m.Intake, m.Choices[0])
	}
	return hd
}

// choiceRow is one programme choice, in order.
type choiceRow struct {
	Rank           int
	ID, Name, Code string
	Route          string
	First, Last    bool
}

type subjectRow struct{ Name, Grade string }

// docItem is one of the intake's documents and what the applicant sent for it.
type docItem struct {
	Key, Label       string
	Required         bool
	Status           string // "", uploaded, verified, rejected
	Reason, Deadline string
	Uploaded         string // when
	Href             string // the file, to look at it again
	Error            string
}

// formPage is one step of the form.
type formPage struct {
	Frame   frameData
	App     appHead
	Step    string
	Steps   []c.Step
	Errors  map[string]string
	Problem string

	// personal details
	FamilyName, GivenNames, Birth, PlaceOfBirth, Sex, Nationality, Email, Phone string
	// programme choice
	Choices    []choiceRow
	Options    []c.Option // programmes still to add
	MaxChoices int
	// exam results
	Kind, Series, Session, Centre, Average string
	Subjects                               []subjectRow
	// documents
	Docs []docItem
	// review
	Review  []reviewSection
	Missing []string
}

type reviewSection struct {
	Title, Href string
	Rows        []c.SummaryRow
}

// draft loads the applicant's application for a step: a draft whose intake takes applications.
// Anything else is shown on its status page.
func (h *handlers) draft(w http.ResponseWriter, r *http.Request, cl caller) (admission.MyApplication, bool) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return admission.MyApplication{}, false
	}
	m, err := h.d.Admissions.MyApplicationByID(r.Context(), id)
	if err != nil {
		h.problem(w, r, cl.frame, err)
		return m, false
	}
	if m.Status != admission.StatusDraft || !m.Intake.Accepting(h.today(r)) {
		redirect(w, r, "/apply/applications/"+m.ID.String())
		return m, false
	}
	return m, true
}

func (h *handlers) formPage(v web.View, r *http.Request, cl caller, m admission.MyApplication, step string) formPage {
	p := formPage{Frame: cl.frame, App: h.head(v, r, m), Step: step, Errors: map[string]string{}}
	p.Frame.Section = "application"
	for n, s := range draftSteps(m) {
		st := c.Step{Number: n + 1, Title: v.T("web.apply.step." + s.key), Href: s.href(m.ID)}
		switch {
		case s.key == step:
			st.State, st.Sub = c.StepCurrent, v.T("web.apply.step.in_progress")
		case s.done:
			st.State, st.Sub = c.StepDone, v.T("web.apply.step.done")
		default:
			st.State, st.Sub = c.StepTodo, v.T("web.apply.step.todo")
		}
		p.Steps = append(p.Steps, st)
	}
	return p
}

// next is the step after this one.
func next(id uuid.UUID, step string) string {
	order := []string{"personal", "choices", "exam", "documents", "review"}
	i := slices.Index(order, step)
	if i < 0 || i == len(order)-1 {
		return "/apply/applications/" + id.String() + "/review"
	}
	return "/apply/applications/" + id.String() + "/" + order[i+1]
}

// saved renders the step again with what went wrong, or goes on to the next step.
func (h *handlers) saved(w http.ResponseWriter, r *http.Request, v web.View, p formPage, id uuid.UUID, err error) {
	if err == nil {
		redirect(w, r, next(id, p.Step))
		return
	}
	if f := fieldOf(err); f != "" {
		p.Errors[f] = message(v, err)
	} else {
		p.Problem = message(v, err)
	}
	web.Render(w, r, statusOf(err), v, stepView(v, p))
}

// ---------- 1 · personal details ----------

func fillPersonal(p *formPage, m admission.MyApplication) {
	p.FamilyName, p.GivenNames, p.PlaceOfBirth, p.Sex, p.Nationality, p.Email, p.Phone =
		m.FamilyName, m.GivenNames, m.PlaceOfBirth, m.Sex, m.Nationality, m.Email, m.Phone
	if m.DateOfBirth != nil {
		p.Birth = m.DateOfBirth.Format(time.DateOnly)
	}
}

func (h *handlers) personalForm(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.personal")
	p := h.formPage(v, r, cl, m, "personal")
	fillPersonal(&p, m)
	web.Render(w, r, http.StatusOK, v, stepView(v, p))
}

func (h *handlers) savePersonal(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.personal")
	p := h.formPage(v, r, cl, m, "personal")
	p.FamilyName, p.GivenNames, p.Birth = r.FormValue("familyName"), r.FormValue("givenNames"), r.FormValue("dateOfBirth")
	p.PlaceOfBirth, p.Sex, p.Nationality, p.Phone = r.FormValue("placeOfBirth"), r.FormValue("sex"), r.FormValue("nationality"), r.FormValue("phone")
	p.Email = m.Email // the sign-in address: not changed here
	in := admission.Personal{FamilyName: p.FamilyName, GivenNames: p.GivenNames, PlaceOfBirth: p.PlaceOfBirth, Sex: p.Sex,
		Nationality: p.Nationality, Email: p.Email, Phone: p.Phone}
	for f, val := range map[string]string{"familyName": p.FamilyName, "givenNames": p.GivenNames} {
		if strings.TrimSpace(val) == "" {
			p.Errors[f] = v.T("web.apply.invalid.required")
		}
	}
	if s := strings.TrimSpace(p.Birth); s != "" {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil || d.After(time.Now()) {
			p.Errors["dateOfBirth"] = v.T("web.apply.invalid.dateOfBirth")
		}
		in.DateOfBirth = &d
	} else {
		p.Errors["dateOfBirth"] = v.T("web.apply.invalid.required")
	}
	if len(p.Errors) > 0 {
		web.Render(w, r, http.StatusUnprocessableEntity, v, stepView(v, p))
		return
	}
	_, err := h.d.Admissions.UpdateMyApplication(r.Context(), m.ID, version(r), admission.Changes{Personal: &in})
	h.saved(w, r, v, p, m.ID, err)
}

// ---------- 2 · programme choice ----------

func (h *handlers) fillChoices(v web.View, p *formPage, m admission.MyApplication, choices []uuid.UUID) {
	p.MaxChoices = m.Intake.MaxChoices
	p.Choices = nil
	for n, id := range choices {
		name, code := programmeName(v, m.Intake, id)
		row := choiceRow{Rank: n + 1, ID: id.String(), Name: name, Code: code, First: n == 0, Last: n == len(choices)-1}
		if ip, ok := m.Intake.Programme(id); ok {
			row.Route = v.T("web.apply.route." + string(ip.Route))
		}
		p.Choices = append(p.Choices, row)
	}
	p.Options = nil
	for _, ip := range m.Intake.Programmes {
		if slices.Contains(choices, ip.ProgrammeID) {
			continue
		}
		name, code := programmeName(v, m.Intake, ip.ProgrammeID)
		p.Options = append(p.Options, c.Option{Value: ip.ProgrammeID.String(),
			Label: name + " · " + code + " · " + v.T("web.apply.route."+string(ip.Route))})
	}
}

func (h *handlers) choicesForm(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.choices")
	p := h.formPage(v, r, cl, m, "choices")
	h.fillChoices(v, &p, m, m.Choices)
	web.Render(w, r, http.StatusOK, v, stepView(v, p))
}

// saveChoices adds, moves or removes one choice (each a submit button, so no JavaScript is
// needed), or goes on to the next step.
func (h *handlers) saveChoices(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.choices")
	p := h.formPage(v, r, cl, m, "choices")
	choices := slices.Clone(m.Choices)
	do, arg, _ := strings.Cut(r.FormValue("do"), ":")
	n, _ := strconv.Atoi(arg)
	switch {
	case do == "next":
		if len(choices) == 0 {
			h.fillChoices(v, &p, m, choices)
			p.Problem = message(v, admission.ErrChoiceCount(m.Intake.MaxChoices))
			web.Render(w, r, http.StatusUnprocessableEntity, v, stepView(v, p))
			return
		}
		redirect(w, r, next(m.ID, "choices"))
		return
	case do == "add":
		id, err := uuid.Parse(r.FormValue("programme"))
		if err != nil {
			redirect(w, r, "/apply/applications/"+m.ID.String()+"/choices")
			return
		}
		choices = append(choices, id)
	case do == "up" && n > 0 && n < len(choices):
		choices[n-1], choices[n] = choices[n], choices[n-1]
	case do == "down" && n >= 0 && n < len(choices)-1:
		choices[n], choices[n+1] = choices[n+1], choices[n]
	case do == "remove" && n >= 0 && n < len(choices):
		choices = slices.Delete(choices, n, n+1)
	default:
		redirect(w, r, "/apply/applications/"+m.ID.String()+"/choices")
		return
	}
	if _, err := h.d.Admissions.UpdateMyApplication(r.Context(), m.ID, version(r), admission.Changes{Choices: choices}); err != nil {
		h.fillChoices(v, &p, m, m.Choices)
		p.Problem = message(v, err) // the concours conflict, too many, …
		web.Render(w, r, statusOf(err), v, stepView(v, p))
		return
	}
	redirect(w, r, "/apply/applications/"+m.ID.String()+"/choices")
}

// ---------- 3 · exam results ----------

// subjectRows is how many subject lines the form offers: what is there and two more, at least four.
func subjectRows(have []admission.Subject) []subjectRow {
	out := make([]subjectRow, 0, 20)
	for _, s := range have {
		out = append(out, subjectRow{Name: s.Name, Grade: s.Grade})
	}
	for len(out) < max(len(have)+2, 4) && len(out) < 20 {
		out = append(out, subjectRow{})
	}
	return out
}

func (h *handlers) examForm(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.exam")
	p := h.formPage(v, r, cl, m, "exam")
	p.Kind = "gce"
	if v.Locale == "fr" {
		p.Kind = "bac"
	}
	var have []admission.Subject
	if e := m.Exam; e != nil {
		p.Kind, p.Series, p.Session, p.Centre, have = e.Kind, e.Series, e.Session, e.Centre, e.Subjects
		if e.Average != nil {
			p.Average = strconv.FormatFloat(*e.Average, 'f', -1, 64)
		}
	}
	p.Subjects = subjectRows(have)
	web.Render(w, r, http.StatusOK, v, stepView(v, p))
}

func (h *handlers) saveExam(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.exam")
	p := h.formPage(v, r, cl, m, "exam")
	_ = r.ParseForm()
	p.Kind, p.Series, p.Session, p.Centre, p.Average = r.FormValue("kind"), r.FormValue("series"), r.FormValue("session"), r.FormValue("centre"), strings.TrimSpace(r.FormValue("average"))
	e := admission.ExamResults{Kind: p.Kind, Series: p.Series, Session: p.Session, Centre: p.Centre, Subjects: []admission.Subject{}}
	var rows []admission.Subject
	for n := range 20 {
		name, grade := strings.TrimSpace(r.FormValue("subject"+strconv.Itoa(n))), strings.TrimSpace(r.FormValue("grade"+strconv.Itoa(n)))
		if name == "" && grade == "" {
			continue
		}
		rows = append(rows, admission.Subject{Name: name, Grade: grade})
	}
	p.Subjects = subjectRows(rows)
	if p.Kind == "gce" || p.Kind == "other" {
		e.Subjects = rows
	}
	if p.Average != "" && p.Kind != "gce" {
		a, err := strconv.ParseFloat(strings.ReplaceAll(p.Average, ",", "."), 64)
		if err != nil {
			p.Errors["average"] = v.T("web.apply.invalid.average")
			web.Render(w, r, http.StatusUnprocessableEntity, v, stepView(v, p))
			return
		}
		e.Average = &a
	}
	if p.Kind == "gce" && len(rows) == 0 {
		p.Errors["subjects"] = v.T("web.apply.invalid.no_subjects")
		web.Render(w, r, http.StatusUnprocessableEntity, v, stepView(v, p))
		return
	}
	_, err := h.d.Admissions.UpdateMyApplication(r.Context(), m.ID, version(r), admission.Changes{Exam: &e})
	h.saved(w, r, v, p, m.ID, err)
}

// ---------- 4 · documents ----------

func (h *handlers) docItems(v web.View, r *http.Request, m admission.MyApplication) []docItem {
	var out []docItem
	loc := h.loc(r)
	for _, spec := range m.Intake.Documents {
		it := docItem{Key: spec.Key, Label: pick(v, spec.LabelEN, spec.LabelFR), Required: spec.Required}
		if d, ok := m.Document(spec.Key); ok {
			it.Status, it.Reason = string(d.Status), d.Reason
			it.Uploaded = stamp(v, d.UploadedAt, loc)
			it.Href = "/apply/applications/" + m.ID.String() + "/documents/" + spec.Key + "/file"
			if d.Deadline != nil {
				it.Deadline = stamp(v, *d.Deadline, loc)
			}
		}
		out = append(out, it)
	}
	return out
}

func (h *handlers) documentsForm(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.documents")
	p := h.formPage(v, r, cl, m, "documents")
	p.Docs = h.docItems(v, r, m)
	web.Render(w, r, http.StatusOK, v, stepView(v, p))
}

// uploadDocument stores the file through the files module and attaches it: to a draft, or as the
// clearer copy admissions asked for (needs info).
func (h *handlers) uploadDocument(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	key := r.PathValue("key")
	err := parseUpload(w, r)
	var file uuid.UUID
	if err == nil {
		file, err = h.upload(r, "file")
	}
	var m admission.MyApplication
	if err == nil {
		m, err = h.d.Admissions.UploadDocument(r.Context(), id, version(r), key, file)
	}
	if err == nil {
		if m.Status == admission.StatusDraft {
			redirect(w, r, "/apply/applications/"+id.String()+"/documents#doc-"+key)
		} else {
			redirect(w, r, "/apply/applications/"+id.String()+"?sent=document")
		}
		return
	}
	// show the page again with the error on the document's row
	m, lerr := h.d.Admissions.MyApplicationByID(r.Context(), id)
	if lerr != nil {
		h.problem(w, r, cl.frame, lerr)
		return
	}
	v := web.NewView(r, "web.apply.step.documents")
	msg := message(v, err)
	if m.Status != admission.StatusDraft {
		h.renderStatus(w, r, cl, m, statusOf(err), map[string]string{key: msg})
		return
	}
	p := h.formPage(v, r, cl, m, "documents")
	p.Docs = h.docItems(v, r, m)
	for n := range p.Docs {
		if p.Docs[n].Key == key {
			p.Docs[n].Error = msg
		}
	}
	web.Render(w, r, statusOf(err), v, stepView(v, p))
}

func (h *handlers) removeDocument(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	if _, err := h.d.Admissions.RemoveDocument(r.Context(), m.ID, version(r), r.PathValue("key")); err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	redirect(w, r, "/apply/applications/"+m.ID.String()+"/documents")
}

// documentFile opens one of the applicant's own files at a short-lived link.
func (h *handlers) documentFile(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	u, _, err := h.d.Admissions.MyDocumentURL(r.Context(), id, r.PathValue("key"))
	if err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	http.Redirect(w, r, u, http.StatusSeeOther)
}

// ---------- 5 · review and submit ----------

func (h *handlers) reviewSections(v web.View, r *http.Request, m admission.MyApplication, edit bool) []reviewSection {
	base := "/apply/applications/" + m.ID.String() + "/"
	link := func(s string) string {
		if edit {
			return base + s
		}
		return ""
	}
	none := v.T("web.apply.review.none")
	or := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return none
		}
		return s
	}
	born := none
	if m.DateOfBirth != nil {
		born = day(v, *m.DateOfBirth)
	}
	sex := none
	if m.Sex != "" {
		sex = v.T("web.apply.sex." + m.Sex)
	}
	out := []reviewSection{{Title: v.T("web.apply.step.personal"), Href: link("personal"), Rows: []c.SummaryRow{
		{Label: v.T("web.apply.personal.name"), Value: or(strings.TrimSpace(m.GivenNames + " " + m.FamilyName))},
		{Label: v.T("web.apply.personal.born"), Value: born, Detail: join(m.PlaceOfBirth, sex, m.Nationality)},
		{Label: v.T("web.apply.personal.contact"), Value: or(m.Email), Detail: m.Phone},
	}}}
	var choices []c.SummaryRow
	for n, id := range m.Choices {
		name, code := programmeName(v, m.Intake, id)
		choices = append(choices, c.SummaryRow{Label: v.T("web.apply.choice." + strconv.Itoa(min(n+1, 3))), Value: name, Detail: code})
	}
	if len(choices) == 0 {
		choices = []c.SummaryRow{{Label: v.T("web.apply.choice.1"), Value: none}}
	}
	out = append(out, reviewSection{Title: v.T("web.apply.step.choices"), Href: link("choices"), Rows: choices})
	exam := []c.SummaryRow{{Label: v.T("web.apply.exam.title"), Value: none}}
	if e := m.Exam; e != nil {
		var subjects []string
		for _, s := range e.Subjects {
			subjects = append(subjects, strings.TrimSpace(s.Name+" "+s.Grade))
		}
		exam = []c.SummaryRow{{Label: v.T("web.apply.exam.kind." + e.Kind), Value: or(join(e.Series, e.Session, e.Centre)),
			Detail: strings.Join(subjects, ", ")}}
		if e.Average != nil {
			exam = append(exam, c.SummaryRow{Label: v.T("web.apply.exam.average"), Value: strconv.FormatFloat(*e.Average, 'f', -1, 64)})
		}
	}
	out = append(out, reviewSection{Title: v.T("web.apply.step.exam"), Href: link("exam"), Rows: exam})
	var docs []c.SummaryRow
	for _, spec := range m.Intake.Documents {
		val := v.T("web.apply.doc.missing")
		if d, ok := m.Document(spec.Key); ok {
			val = v.T("web.apply.doc." + string(d.Status))
		} else if !spec.Required {
			val = v.T("web.apply.doc.optional_missing")
		}
		docs = append(docs, c.SummaryRow{Label: pick(v, spec.LabelEN, spec.LabelFR), Value: val})
	}
	return append(out, reviewSection{Title: v.T("web.apply.step.documents"), Href: link("documents"), Rows: docs})
}

func join(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}

// missingText is what still stops the draft being submitted, in words.
func missingText(v web.View, m admission.MyApplication) []string {
	var out []string
	for _, x := range m.Missing {
		if k, ok := strings.CutPrefix(x, "document:"); ok {
			out = append(out, tr(v.T("web.apply.missing.document"), "{doc}", docLabel(v, m.Intake.Intake, k)))
			continue
		}
		out = append(out, v.T("web.apply.missing."+x))
	}
	return out
}

func (h *handlers) reviewPage(v web.View, r *http.Request, cl caller, m admission.MyApplication) formPage {
	p := h.formPage(v, r, cl, m, "review")
	p.Review = h.reviewSections(v, r, m, true)
	p.Missing = missingText(v, m)
	return p
}

func (h *handlers) review(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.review")
	web.Render(w, r, http.StatusOK, v, stepView(v, h.reviewPage(v, r, cl, m)))
}

func (h *handlers) submit(w http.ResponseWriter, r *http.Request, cl caller) {
	m, ok := h.draft(w, r, cl)
	if !ok {
		return
	}
	v := web.NewView(r, "web.apply.step.review")
	if r.FormValue("confirm") != "yes" {
		p := h.reviewPage(v, r, cl, m)
		p.Errors["confirm"] = v.T("web.apply.review.confirm_needed")
		web.Render(w, r, http.StatusUnprocessableEntity, v, stepView(v, p))
		return
	}
	if _, err := h.d.Admissions.Submit(r.Context(), m.ID, version(r)); err != nil {
		p := h.reviewPage(v, r, cl, m)
		p.Problem = message(v, err)
		web.Render(w, r, statusOf(err), v, stepView(v, p))
		return
	}
	redirect(w, r, "/apply/applications/"+m.ID.String()+"?sent=submitted")
}

// ---------- uploads (as in the student documents: no JavaScript, the server PUTs the file) ----------

var errNoFile = apperr.Invalid("file.not_uploaded", map[string]any{"field": "file"})

func (h *handlers) upload(r *http.Request, field string) (uuid.UUID, error) {
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return uuid.Nil, errNoFile
	}
	defer func() { _ = f.Close() }()
	return h.store(r.Context(), f, hdr)
}

func (h *handlers) store(ctx context.Context, f multipart.File, hdr *multipart.FileHeader) (uuid.UUID, error) {
	if hdr.Size <= 0 {
		return uuid.Nil, errNoFile
	}
	contentType := hdr.Header.Get("Content-Type")
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = strings.TrimSpace(contentType[:i])
	}
	slot, err := h.d.Files.RequestUpload(ctx, files.PurposeDocument, hdr.Filename, contentType, hdr.Size)
	if err != nil {
		return uuid.Nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, slot.URL, io.LimitReader(f, hdr.Size))
	if err != nil {
		return uuid.Nil, files.ErrUnavailable
	}
	req.ContentLength = hdr.Size
	req.Header.Set("Content-Type", contentType)
	client := h.d.Uploads
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return uuid.Nil, files.ErrUnavailable
	}
	_ = res.Body.Close()
	if res.StatusCode >= 300 {
		return uuid.Nil, files.ErrUnavailable
	}
	if _, err := h.d.Files.Confirm(ctx, slot.File.ID); err != nil {
		return uuid.Nil, err
	}
	return slot.File.ID, nil
}

// maxForm is the most a form with one file may weigh: the files module's limit and the fields.
const maxForm = files.MaxBytes + 64<<10

// parseUpload reads a multipart form. A form too large gives the files module's "too large".
func parseUpload(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	err := r.ParseMultipartForm(maxForm)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return files.ErrTooLarge
	}
	return nil
}
