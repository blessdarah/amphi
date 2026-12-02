package student

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/files"
	records "unisys/internal/lifecycle/student"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// The student's record and requests (Student flows S-01 to S-05, Paper "S01-W08 Check your
// profile", "S01-W12 Profile"): the Requests tab with the first-days checklist, the profile with
// its editable contacts and locked identity, the documents checklist, a correction to a locked
// field with proof, and a deferral, withdrawal or return. Every rule is the student service's.

// ---------- the Requests tab (S-01 checklist, S-04 and S-05 lists) ----------

type hubPage struct {
	Frame       homePage
	Help        bool   // the school runs Requests & helpdesk (M27): the Help row
	Sent        string // "correction", "status", "cancelled", "reply": what was just done
	Checklist   []checkStep
	ChecksDone  int
	DocsLeft    int
	StatusLabel string
	StatusTone  c.Tone
	Kinds       []string // what the student may ask for now: defer, withdraw or return
	Corrections []correctionRow
	Requests    []requestRow
	Error       string // a cancel or reply that failed

	RequestsPager, CorrectionsPager *c.PagerProps // nil: the list fits on one page
}

// checkStep is one step of the first-days checklist (S-01): profile, documents, fees.
type checkStep struct {
	Title, Body, Href, Action string
	Done                      bool
}

type correctionRow struct {
	ID, Field, Old, New, Reason string
	Status                      string
	Tone                        c.Tone
	Note, When                  string
	NeedsInfo                   bool
	Version                     int
}

type requestRow struct {
	ID, Kind, Reason, Dates string
	Status                  string
	Tone                    c.Tone
	Note, When              string
	Cancel                  bool
	Version                 int
}

func (h *handlers) requestsHub(w http.ResponseWriter, r *http.Request) {
	h.renderHub(w, r, http.StatusOK, "")
}

func (h *handlers) renderHub(w http.ResponseWriter, r *http.Request, status int, problem string) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.student.requests.title")
	pr, err := h.d.Students.MyProfile(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	docs, err := h.d.Students.MyDocuments(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	cs, err := h.d.Students.MyCorrections(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	rs, err := h.d.Students.MyRequests(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	p := hubPage{Frame: fp, Sent: r.URL.Query().Get("sent"), Error: problem, DocsLeft: docsLeft(docs), Help: h.helpOn(ctx)}
	p.StatusLabel, p.StatusTone = studentStatus(v, pr.Student.Status)
	feesDone := false
	if h.d.Fees != nil {
		if fv, err := h.d.Fees.GetMyFees(ctx); err == nil {
			feesDone = fv.NextInstalment == nil
		}
	}
	p.Checklist = checklist(v, pr.Student.Contact, p.DocsLeft, feesDone)
	for _, s := range p.Checklist {
		if s.Done {
			p.ChecksDone++
		}
	}
	p.Kinds = askable(pr.Student.Status, rs)
	hubLists(v, r, &p, dash.Now(ctx, h.d.Clock), rs, cs)
	web.Render(w, r, status, v, hubView(v, p))
}

// The Requests tab has two lists, each with its own page keys, and each keeps the other's place.
var hubKeys = []string{"req_page", "req_rows", "cor_page", "cor_rows"}

// hubLists pages the status requests and the corrections (each capped per student by the
// service) in memory; the pager shows only when a list runs past one page.
func hubLists(v web.View, r *http.Request, p *hubPage, now time.Time, rs []records.StatusRequest, cs []records.Correction) {
	lr := listOf(r, "/requests", "req_", hubKeys...)
	for _, x := range web.Slice(&lr.Table, rs) {
		p.Requests = append(p.Requests, requestRowOf(v, now, x))
	}
	if lr.pages(len(rs)) {
		pg := lr.pager(v, len(rs), len(p.Requests))
		p.RequestsPager = &pg
	}
	lc := listOf(r, "/requests", "cor_", hubKeys...)
	for _, x := range web.Slice(&lc.Table, cs) {
		p.Corrections = append(p.Corrections, correctionRowOf(v, now, x))
	}
	if lc.pages(len(cs)) {
		pg := lc.pager(v, len(cs), len(p.Corrections))
		p.CorrectionsPager = &pg
	}
}

// docsLeft counts required documents still to upload, or to upload again after a rejection.
func docsLeft(docs []records.DocumentState) int {
	n := 0
	for _, d := range docs {
		if !d.Requirement.Required {
			continue
		}
		if d.Submission == nil || d.Submission.Status == records.DocumentRejected {
			n++
		}
	}
	return n
}

// checklist is the first-days checklist: 1 profile (a phone and an emergency contact on file),
// 2 documents (none left to upload), 3 fees (no instalment left to pay).
func checklist(v web.View, ct records.Contact, docsLeft int, feesDone bool) []checkStep {
	docBody := v.T("web.student.requests.check.documents_done")
	if docsLeft > 0 {
		docBody = strings.ReplaceAll(v.T(plural(docsLeft, "web.student.requests.check.documents_left_one", "web.student.requests.check.documents_left")),
			"{n}", strconv.Itoa(docsLeft))
	}
	return []checkStep{
		{Title: v.T("web.student.requests.check.profile"), Body: v.T("web.student.requests.check.profile_body"), Href: "/profile",
			Action: v.T("web.student.requests.check.profile_action"), Done: ct.Phone != "" && ct.EmergencyName != "" && ct.EmergencyPhone != ""},
		{Title: v.T("web.student.requests.check.documents"), Body: docBody, Href: "/documents",
			Action: v.T("web.student.requests.check.documents_action"), Done: docsLeft == 0},
		{Title: v.T("web.student.requests.check.fees"), Body: v.T("web.student.requests.check.fees_body"), Href: "/fees",
			Action: v.T("web.student.requests.check.fees_action"), Done: feesDone},
	}
}

// askable is what the student may ask for in their status (the service has the last word),
// none while one is open.
func askable(st records.Status, rs []records.StatusRequest) []string {
	for _, r := range rs {
		if r.Status == records.RequestSubmitted || r.Status == records.RequestReturned || r.Status == records.RequestApproved {
			return nil
		}
	}
	switch st {
	case records.StatusActive:
		return []string{string(records.KindDefer), string(records.KindWithdraw)}
	case records.StatusDeferred:
		return []string{string(records.KindReturn)}
	}
	return nil
}

func studentStatus(v web.View, s records.Status) (string, c.Tone) {
	tone := c.Neutral
	switch s {
	case records.StatusActive:
		tone = c.Success
	case records.StatusDeferred, records.StatusSuspended:
		tone = c.Warning
	case records.StatusWithdrawn:
		tone = c.Danger
	}
	return v.T("web.student.profile.status." + string(s)), tone
}

func correctionRowOf(v web.View, now time.Time, x records.Correction) correctionRow {
	tone := c.Info
	switch x.Status {
	case records.CorrectionNeedsInfo:
		tone = c.Warning
	case records.CorrectionApproved:
		tone = c.Success
	case records.CorrectionRejected:
		tone = c.Danger
	}
	return correctionRow{ID: x.ID.String(), Field: v.T("web.student.profile.field." + x.Field), Old: fieldValue(v, x.Field, x.OldValue),
		New: fieldValue(v, x.Field, x.NewValue), Reason: x.Reason, Status: v.T("web.student.requests.correction_status." + string(x.Status)),
		Tone: tone, Note: x.Note, When: stamp(v, now, x.CreatedAt), NeedsInfo: x.Status == records.CorrectionNeedsInfo, Version: x.Version}
}

func requestRowOf(v web.View, now time.Time, x records.StatusRequest) requestRow {
	tone := c.Info
	switch x.Status {
	case records.RequestReturned:
		tone = c.Warning
	case records.RequestApproved, records.RequestRecorded:
		tone = c.Success
	case records.RequestRejected:
		tone = c.Danger
	case records.RequestCancelled:
		tone = c.Neutral
	}
	dates := strings.ReplaceAll(v.T("web.student.requests.from"), "{date}", dash.ShortDate(v, x.EffectiveOn)+" "+strconv.Itoa(x.EffectiveOn.Year()))
	if x.UntilOn != nil {
		dates = dash.Range(v, x.EffectiveOn, *x.UntilOn)
	}
	return requestRow{ID: x.ID.String(), Kind: v.T("web.student.requests.kind." + string(x.Kind)), Reason: x.Reason, Dates: dates,
		Status: v.T("web.student.requests.status." + string(x.Status)), Tone: tone, Note: x.DecisionNote, When: stamp(v, now, x.CreatedAt),
		Cancel: x.Status == records.RequestSubmitted || x.Status == records.RequestReturned, Version: x.Version}
}

// fieldValue shows a record value: the sex in words, a date as a date.
func fieldValue(v web.View, field, value string) string {
	switch {
	case value == "":
		return "—"
	case field == "sex":
		return v.T("web.student.profile.sex." + value)
	case field == "date_of_birth":
		if t, err := time.Parse(time.DateOnly, value); err == nil {
			return strconv.Itoa(t.Day()) + " " + dash.Month(v, t, false) + " " + strconv.Itoa(t.Year())
		}
	}
	return value
}

// ---------- S-02 profile ----------

type profilePage struct {
	Frame       homePage
	Name        string
	Matricule   string
	ProgLine    string
	StatusLabel string
	StatusTone  c.Tone
	Locked      []lockedRow
	Contact     contactForm
	Errs        map[string]string
	Saved       string // "contact", or "phone": saved, and the new number isn't verified
}

// lockedRow is a field from the registry. Field is set when a correction may change it.
type lockedRow struct {
	Label, Value, Field string
	Mono, Pending       bool
}

type contactForm struct {
	Phone, Email, Address, EmergencyName, EmergencyPhone string
	PhoneVerified                                        bool
	Version                                              int
}

func (h *handlers) profile(w http.ResponseWriter, r *http.Request) {
	h.renderProfile(w, r, http.StatusOK, nil, nil)
}

func (h *handlers) renderProfile(w http.ResponseWriter, r *http.Request, status int, form *contactForm, errs map[string]string) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.student.profile.title")
	pr, err := h.d.Students.MyProfile(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	cs, err := h.d.Students.MyCorrections(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	st, per := pr.Student, pr.Person
	p := profilePage{Frame: fp, Name: strings.TrimSpace(per.GivenNames + " " + per.FamilyName), Matricule: st.Matricule, Errs: errs,
		Saved: r.URL.Query().Get("saved")}
	p.StatusLabel, p.StatusTone = studentStatus(v, st.Status)
	programme := ""
	if h.d.Programmes != nil {
		if pg, err := h.d.Programmes.Get(ctx, st.ProgrammeID); err == nil {
			programme = pg.NameEN
			if v.Locale == "fr" && pg.NameFR != "" {
				programme = pg.NameFR
			}
		}
	}
	level := ""
	if st.Level > 0 {
		level = strings.ReplaceAll(v.T("web.student.home.level"), "{n}", strconv.Itoa(st.Level))
	}
	p.ProgLine = join(programme, level)
	open := map[string]bool{}
	for _, x := range cs {
		if x.Status == records.CorrectionSubmitted || x.Status == records.CorrectionNeedsInfo {
			open[x.Field] = true
		}
	}
	for _, f := range records.CorrectionFields {
		p.Locked = append(p.Locked, lockedRow{Label: v.T("web.student.profile.field." + f), Value: fieldValue(v, f, per.Value(f)), Field: f, Pending: open[f]})
	}
	p.Locked = append(p.Locked,
		lockedRow{Label: v.T("web.student.profile.matricule"), Value: st.Matricule, Mono: true},
		lockedRow{Label: v.T("web.student.profile.programme"), Value: or(programme, "—")},
		lockedRow{Label: v.T("web.student.profile.level"), Value: or(strconv.Itoa(st.Level), "—")})
	ct := st.Contact
	p.Contact = contactForm{Phone: ct.Phone, Email: ct.Email, Address: ct.Address, EmergencyName: ct.EmergencyName,
		EmergencyPhone: ct.EmergencyPhone, PhoneVerified: ct.PhoneVerified, Version: st.Version}
	if form != nil {
		form.PhoneVerified = ct.PhoneVerified && form.Phone == ct.Phone
		p.Contact = *form
	}
	web.Render(w, r, status, v, profileView(v, p))
}

// saveContact is S-02's one action: the contacts a student keeps. A new phone is saved
// unverified (the service's rule); the page says so.
func (h *handlers) saveContact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f := contactForm{Phone: r.FormValue("phone"), Email: r.FormValue("email"), Address: r.FormValue("address"),
		EmergencyName: r.FormValue("emergencyName"), EmergencyPhone: r.FormValue("emergencyPhone")}
	f.Version, _ = strconv.Atoi(r.FormValue("version"))
	before, err := h.d.Students.MyProfile(ctx)
	if err == nil {
		_, err = h.d.Students.UpdateMyContact(ctx, f.Version, records.ContactChanges{Phone: &f.Phone, Email: &f.Email, Address: &f.Address,
			EmergencyName: &f.EmergencyName, EmergencyPhone: &f.EmergencyPhone})
	}
	if err != nil {
		v := web.NewView(r, "web.student.profile.title")
		field := fieldOf(err)
		if field == "" {
			field = "form"
		}
		h.renderProfile(w, r, http.StatusUnprocessableEntity, &f, map[string]string{field: message(v.Locale, err)})
		return
	}
	saved := "contact"
	if strings.TrimSpace(f.Phone) != before.Student.Contact.Phone && strings.TrimSpace(f.Phone) != "" {
		saved = "phone"
	}
	redirect(w, r, "/profile?saved="+saved)
}

// ---------- S-03 documents ----------

type docsPage struct {
	Frame homePage
	Rows  []docRow
	Left  int
	Sent  string // the requirement code just uploaded
}

type docRow struct {
	ReqID, Code, Name string
	Required          bool
	State             string // todo, uploaded, accepted, rejected
	StateLabel        string
	Tone              c.Tone
	Reason, Updated   string
	CanUpload         bool
	Error             string
}

func (h *handlers) documents(w http.ResponseWriter, r *http.Request) {
	h.renderDocuments(w, r, http.StatusOK, uuid.Nil, "")
}

func (h *handlers) renderDocuments(w http.ResponseWriter, r *http.Request, status int, failed uuid.UUID, problem string) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.student.documents.title")
	docs, err := h.d.Students.MyDocuments(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	now := dash.Now(ctx, h.d.Clock)
	p := docsPage{Frame: fp, Left: docsLeft(docs), Sent: r.URL.Query().Get("sent")}
	for _, d := range docs {
		row := docRow{ReqID: d.Requirement.ID.String(), Code: d.Requirement.Code, Name: d.Requirement.NameEN, Required: d.Requirement.Required,
			State: "todo", Tone: c.Neutral, CanUpload: true}
		if v.Locale == "fr" && d.Requirement.NameFR != "" {
			row.Name = d.Requirement.NameFR
		}
		if s := d.Submission; s != nil {
			row.State, row.Updated = string(s.Status), stamp(v, now, s.UpdatedAt)
			switch s.Status {
			case records.DocumentUploaded:
				row.Tone = c.Info
			case records.DocumentAccepted:
				row.Tone, row.CanUpload = c.Success, false
			case records.DocumentRejected:
				row.Tone, row.Reason = c.Danger, s.RejectReason
			}
		}
		row.StateLabel = v.T("web.student.documents.state." + row.State)
		if d.Requirement.ID == failed {
			row.Error = problem
		}
		p.Rows = append(p.Rows, row)
	}
	web.Render(w, r, status, v, documentsView(v, p))
}

// submitDocument uploads the file through the files module, then links it to the requirement
// (a first upload, or one after a rejection).
func (h *handlers) submitDocument(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := uuid.Parse(r.PathValue("requirement"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	err = parseUpload(w, r)
	var file uuid.UUID
	if err == nil {
		file, err = h.upload(r, "file", files.PurposeDocument)
	}
	if err == nil {
		_, err = h.d.Students.SubmitDocument(ctx, req, file)
	}
	if err != nil {
		v := web.NewView(r, "web.student.documents.title")
		h.renderDocuments(w, r, http.StatusUnprocessableEntity, req, message(v.Locale, err))
		return
	}
	code := ""
	if docs, err := h.d.Students.MyDocuments(ctx); err == nil {
		for _, d := range docs {
			if d.Requirement.ID == req {
				code = d.Requirement.Code
			}
		}
	}
	redirect(w, r, "/documents?sent="+code+"#doc-"+code)
}

// ---------- S-04 a correction to a locked field ----------

type correctionPage struct {
	Frame         homePage
	Field         string
	Fields        []c.Option
	Record        []c.SummaryRow // the identity on the record now
	Value, Reason string
	Errs          map[string]string
}

func (h *handlers) correctionForm(w http.ResponseWriter, r *http.Request) {
	h.renderCorrection(w, r, http.StatusOK, r.URL.Query().Get("field"), "", "", nil)
}

func (h *handlers) renderCorrection(w http.ResponseWriter, r *http.Request, status int, field, value, reason string, errs map[string]string) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.requests.correction.title")
	pr, err := h.d.Students.MyProfile(r.Context())
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	if !slices.Contains(records.CorrectionFields, field) {
		field = records.CorrectionFields[0]
	}
	p := correctionPage{Frame: fp, Field: field, Value: value, Reason: reason, Errs: errs}
	for _, f := range records.CorrectionFields {
		label := v.T("web.student.profile.field." + f)
		p.Fields = append(p.Fields, c.Option{Value: f, Label: label})
		p.Record = append(p.Record, c.SummaryRow{Label: label, Value: fieldValue(v, f, pr.Person.Value(f))})
	}
	web.Render(w, r, status, v, correctionFormView(v, p))
}

func (h *handlers) requestCorrection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	err := parseUpload(w, r)
	field, value, reason := r.FormValue("field"), r.FormValue("newValue"), r.FormValue("reason")
	var proof uuid.UUID
	if err == nil && strings.TrimSpace(value) == "" {
		err = invalidField("newValue")
	}
	if err == nil {
		proof, err = h.upload(r, "proof", files.PurposeEvidence)
	}
	if err == nil {
		_, err = h.d.Students.RequestCorrection(ctx, field, value, reason, proof)
	}
	if err != nil {
		v := web.NewView(r, "web.student.requests.correction.title")
		key := fieldOf(err)
		switch key {
		case "", "field":
			key = "form"
		case "file":
			key = "proof"
		}
		h.renderCorrection(w, r, http.StatusUnprocessableEntity, field, value, reason, map[string]string{key: message(v.Locale, err)})
		return
	}
	redirect(w, r, "/requests?sent=correction")
}

// replyCorrection answers "needs more information": a new value, new proof, or both.
func (h *handlers) replyCorrection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	err = parseUpload(w, r)
	version, _ := strconv.Atoi(r.FormValue("version"))
	var proof *uuid.UUID
	if err == nil && r.MultipartForm != nil && len(r.MultipartForm.File["proof"]) > 0 && r.MultipartForm.File["proof"][0].Size > 0 {
		var f uuid.UUID
		if f, err = h.upload(r, "proof", files.PurposeEvidence); err == nil {
			proof = &f
		}
	}
	if err == nil {
		_, err = h.d.Students.ReplyCorrection(ctx, id, version, r.FormValue("newValue"), proof)
	}
	if err != nil {
		v := web.NewView(r, "web.student.requests.title")
		h.renderHub(w, r, http.StatusUnprocessableEntity, message(v.Locale, err))
		return
	}
	redirect(w, r, "/requests?sent=reply")
}

// ---------- S-05 deferral, withdrawal, return ----------

type statusPage struct {
	Frame                             homePage
	Kind                              string
	Reason, Effective, Until, Confirm string
	Word                              string // what to type to confirm a withdrawal
	Errs                              map[string]string
}

func (h *handlers) statusForm(w http.ResponseWriter, r *http.Request) {
	h.renderStatus(w, r, http.StatusOK, statusPage{Kind: r.URL.Query().Get("kind")})
}

func (h *handlers) renderStatus(w http.ResponseWriter, r *http.Request, status int, p statusPage) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	if !records.RequestKind(p.Kind).SelfService() {
		redirect(w, r, "/requests")
		return
	}
	v := web.NewView(r, "web.student.requests.status_form.title_"+p.Kind)
	p.Frame, p.Word = fp, v.T("web.student.requests.withdraw.word")
	web.Render(w, r, status, v, statusView(v, p))
}

func (h *handlers) requestStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uerr := parseUpload(w, r)
	v := web.NewView(r, "web.student.requests.title")
	p := statusPage{Kind: r.FormValue("kind"), Reason: r.FormValue("reason"), Effective: r.FormValue("effectiveOn"),
		Until: r.FormValue("untilOn"), Confirm: r.FormValue("confirm")}
	in := records.RequestInput{Kind: records.RequestKind(p.Kind), Reason: p.Reason}
	errs := map[string]string{}
	if uerr != nil {
		errs["evidence"] = message(v.Locale, uerr)
	}
	if t, perr := time.Parse(time.DateOnly, p.Effective); perr == nil {
		in.EffectiveOn = t
	} else {
		errs["effectiveOn"] = v.T("web.student.requests.invalid.effectiveOn")
	}
	if p.Until != "" {
		if t, perr := time.Parse(time.DateOnly, p.Until); perr == nil {
			in.UntilOn = &t
		} else {
			errs["untilOn"] = v.T("web.student.requests.invalid.untilOn")
		}
	}
	// a withdrawal can't be undone by the student: they type the word to say they mean it
	if p.Kind == string(records.KindWithdraw) && !strings.EqualFold(strings.TrimSpace(p.Confirm), v.T("web.student.requests.withdraw.word")) {
		errs["confirm"] = v.T("web.student.requests.withdraw.confirm_error")
	}
	var err error
	if len(errs) == 0 && r.MultipartForm != nil && len(r.MultipartForm.File["evidence"]) > 0 && r.MultipartForm.File["evidence"][0].Size > 0 {
		var f uuid.UUID
		if f, err = h.upload(r, "evidence", files.PurposeEvidence); err == nil {
			in.EvidenceFileID = &f
		}
	}
	if err == nil && len(errs) == 0 {
		_, err = h.d.Students.RequestMine(ctx, in)
	}
	if err != nil {
		key := fieldOf(err)
		switch key {
		case "", "kind":
			key = "form"
		case "file":
			key = "evidence"
		}
		errs[key] = message(v.Locale, err)
	}
	if len(errs) > 0 {
		p.Errs = errs
		h.renderStatus(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	redirect(w, r, "/requests?sent=status")
}

func (h *handlers) cancelStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	version, _ := strconv.Atoi(r.FormValue("version"))
	if _, err := h.d.Students.CancelRequest(r.Context(), id, version); err != nil {
		v := web.NewView(r, "web.student.requests.title")
		h.renderHub(w, r, http.StatusConflict, message(v.Locale, err))
		return
	}
	redirect(w, r, "/requests?sent=cancelled")
}

func or(a, b string) string {
	if a != "" && a != "0" {
		return a
	}
	return b
}
