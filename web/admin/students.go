package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/programme"
	"unisys/internal/lifecycle/student"
	"unisys/web"
	c "unisys/web/components"
)

// Students → Records (A-14, Paper P3-14): the records table in the caller's scope, a student's
// record page, and the queues: documents to review (faculty officer), corrections to locked
// fields (the Registrar decides), and status changes (entered by an officer, approved, returned
// or refused by the Vice-Dean student records, recorded by the Registrar). Rights are the
// service's, asked per student (student.RightsOn), so a page shows only what would be allowed.

const studentsPageSize = 50

// ---------- the records table ----------

type studentsPage struct {
	Rows       []student.Listed
	Programmes map[uuid.UUID]string // codes
	Status     string
	Q          string
	After      string
	Next       string
	Notice     string
}

func (h *handlers) studentsList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.title")
	q := r.URL.Query()
	p := studentsPage{Status: q.Get("status"), Q: strings.TrimSpace(q.Get("q")), After: q.Get("after"), Programmes: h.programmeCodes(ctx),
		Notice: noticeText(v, "students", q.Get("done"), "1")}
	switch student.Status(p.Status) {
	case student.StatusActive, student.StatusDeferred, student.StatusSuspended, student.StatusWithdrawn, student.StatusGraduated:
	default:
		p.Status = ""
	}
	rows, next, err := h.d.Students.ListStudents(ctx, student.StudentFilter{Status: student.Status(p.Status), Query: p.Q, After: p.After}, studentsPageSize)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Rows, p.Next = rows, next
	web.Render(w, r, http.StatusOK, v, studentsView(v, h.studentsShell(r, v, "students"), p))
}

// programmeCodes are every programme's code by id, for the tables.
func (h *handlers) programmeCodes(ctx context.Context) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	page, err := h.d.Programmes.List(ctx, programme.Filter{}, 1000)
	if err != nil {
		return out
	}
	for _, p := range page.Items {
		out[p.ID] = p.Code
	}
	return out
}

func studentStatus(v web.View, s student.Status) (string, c.Tone) {
	tone := c.Neutral
	switch s {
	case student.StatusActive:
		tone = c.Success
	case student.StatusDeferred:
		tone = c.Info
	case student.StatusSuspended:
		tone = c.Danger
	case student.StatusGraduated:
		tone = c.Info
	}
	return v.T("web.admin.students.status." + string(s)), tone
}

func studentsBack(p studentsPage, more ...string) string {
	return withQuery("/admin/students", append([]string{"status", p.Status, "q", p.Q}, more...)...)
}

// ---------- one student ----------

type recordPage struct {
	P          student.Profile
	Programme  string
	R          student.Rights
	Requests   []student.StatusRequest
	Programmes []c.Option // for a transfer
	Request    *statusForm
	Notice     string
}

type statusForm struct {
	Kind, Reason, Effective, Until, ToProgramme, ToLevel string
	Errs                                                 map[string]string
	Alert                                                string
}

func (h *handlers) studentRecord(w http.ResponseWriter, r *http.Request) {
	h.renderRecord(w, r, http.StatusOK, nil)
}

func (h *handlers) renderRecord(w http.ResponseWriter, r *http.Request, status int, form *statusForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.record")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	prof, err := h.d.Students.GetProfile(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := recordPage{P: prof, R: h.d.Students.RightsOn(ctx, id), Notice: noticeText(v, "students", r.URL.Query().Get("done"), "1")}
	if pr, err := h.d.Programmes.Get(ctx, prof.Student.ProgrammeID); err == nil {
		p.Programme = pr.Code + " · " + pr.NameEN
		if v.Locale == "fr" {
			p.Programme = pr.Code + " · " + pr.NameFR
		}
	}
	p.Requests, _ = h.d.Students.Requests(ctx, &id, "", 20)
	switch {
	case form != nil:
		p.Request = form
	case r.URL.Query().Get("request") == "1" && p.R.Request:
		p.Request = &statusForm{Effective: time.Now().Format(time.DateOnly), Errs: map[string]string{}}
	}
	if p.Request != nil {
		p.Programmes = h.programmeOptions(ctx, v)
	}
	web.Render(w, r, status, v, recordView(v, h.studentsShell(r, v, "students"), p))
}

func (h *handlers) programmeOptions(ctx context.Context, v web.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.admin.students.request.pick_programme")}}
	active := programme.StatusActive
	page, err := h.d.Programmes.List(ctx, programme.Filter{Status: &active}, 500)
	if err != nil {
		return out
	}
	for _, p := range page.Items {
		name := p.NameEN
		if v.Locale == "fr" {
			name = p.NameFR
		}
		out = append(out, c.Option{Value: p.ID.String(), Label: p.Code + " · " + name})
	}
	return out
}

// requestStatusChange enters a status change for a student (A-14): it goes to the Vice-Dean.
func (h *handlers) requestStatusChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.record")
	f := &statusForm{Kind: r.PostFormValue("kind"), Reason: strings.TrimSpace(r.PostFormValue("reason")), Effective: r.PostFormValue("effective"),
		Until: r.PostFormValue("until"), ToProgramme: r.PostFormValue("toProgramme"), ToLevel: r.PostFormValue("toLevel"), Errs: map[string]string{}}
	back := "/admin/students/" + id.String() + "?request=1"
	fail := func() {
		w.Header().Set("HX-Replace-Url", back)
		h.renderRecord(w, r, http.StatusUnprocessableEntity, f)
	}
	in := student.RequestInput{Kind: student.RequestKind(f.Kind), Reason: f.Reason}
	if t, err := time.Parse(time.DateOnly, f.Effective); err == nil {
		in.EffectiveOn = t
	} else {
		f.Errs["effectiveOn"] = v.T("web.admin.students.invalid.date")
		fail()
		return
	}
	if f.Until != "" {
		t, err := time.Parse(time.DateOnly, f.Until)
		if err != nil {
			f.Errs["untilOn"] = v.T("web.admin.students.invalid.date")
			fail()
			return
		}
		in.UntilOn = &t
	}
	if in.Kind == student.KindTransfer {
		if pid, err := uuid.Parse(f.ToProgramme); err == nil {
			in.ToProgrammeID = &pid
		}
		if n, err := strconv.Atoi(f.ToLevel); err == nil {
			in.ToLevel = &n
		}
	}
	if _, err := h.d.Students.RequestFor(ctx, id, in); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if fe := fieldErrors(v.Locale, err); fe != nil {
			for k, m := range fe {
				f.Errs[k] = m
			}
		} else {
			f.Alert = message(v.Locale, err)
		}
		fail()
		return
	}
	redirect(w, r, "/admin/students/"+id.String()+"?done=requested")
}

// studentFile opens a file on a student's record (a document, proof or evidence) through a
// short-lived link.
func (h *handlers) studentFile(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(r.PathValue("id"))
	file, err2 := uuid.Parse(r.PathValue("file"))
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	to, _, err := h.d.Students.FileURL(r.Context(), id, file)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// ---------- status changes ----------

type requestsPage struct {
	Status string // submitted, approved, returned, recorded, "" all
	Rows   []requestRow
	Decide *requestDecision
	Notice string
	Alert  string
}

type requestRow struct {
	Q       student.StatusRequest
	Student *student.Profile
	R       student.Rights
}

type requestDecision struct {
	Row  requestRow
	Note string
	Errs map[string]string
}

func (h *handlers) statusRequests(w http.ResponseWriter, r *http.Request) {
	h.renderRequests(w, r, http.StatusOK, nil, "")
}

func (h *handlers) renderRequests(w http.ResponseWriter, r *http.Request, status int, failed *requestDecision, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.requests")
	q := r.URL.Query()
	p := requestsPage{Status: q.Get("status"), Notice: noticeText(v, "students", q.Get("done"), "1"), Alert: alert}
	switch student.RequestStatus(p.Status) {
	case student.RequestApproved, student.RequestReturned, student.RequestRecorded, student.RequestRejected, student.RequestCancelled:
	case "all":
	default:
		p.Status = string(student.RequestSubmitted)
	}
	filter := student.RequestStatus(p.Status)
	if p.Status == "all" {
		filter = ""
	}
	list, err := h.d.Students.Requests(ctx, nil, filter, 100)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	profiles := map[uuid.UUID]*student.Profile{}
	rights := map[uuid.UUID]student.Rights{}
	for _, x := range list {
		if _, ok := profiles[x.StudentID]; !ok {
			if pr, err := h.d.Students.GetProfile(ctx, x.StudentID); err == nil {
				profiles[x.StudentID] = &pr
			} else {
				profiles[x.StudentID] = nil
			}
			rights[x.StudentID] = h.d.Students.RightsOn(ctx, x.StudentID)
		}
		row := requestRow{Q: x, Student: profiles[x.StudentID], R: rights[x.StudentID]}
		p.Rows = append(p.Rows, row)
		if failed != nil && failed.Row.Q.ID == x.ID {
			failed.Row = row
			p.Decide = failed
		} else if failed == nil && q.Get("decide") == x.ID.String() && row.R.Approve && x.Status == student.RequestSubmitted {
			p.Decide = &requestDecision{Row: row, Errs: map[string]string{}}
		}
	}
	web.Render(w, r, status, v, requestsView(v, h.studentsShell(r, v, "status"), p))
}

// decideStatusRequest is the Vice-Dean's answer: approve, return or refuse (a note is needed
// for the last two).
func (h *handlers) decideStatusRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.requests")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	decision, note := r.PostFormValue("decision"), strings.TrimSpace(r.PostFormValue("note"))
	f := &requestDecision{Row: requestRow{Q: student.StatusRequest{ID: id}}, Note: note, Errs: map[string]string{}}
	fail := func(msg string) {
		f.Errs["note"] = msg
		r.URL.RawQuery = ""
		w.Header().Set("HX-Replace-Url", "/admin/students/status-requests?decide="+id.String())
		h.renderRequests(w, r, http.StatusUnprocessableEntity, f, "")
	}
	if decision != "approve" && note == "" {
		fail(v.T("web.admin.students.decide.note_required"))
		return
	}
	if _, err := h.d.Students.DecideRequest(ctx, id, version, decision, note); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		fail(message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/students/status-requests?done=decided")
}

// recordStatusRequest is the Registrar's last step: the record changes now.
func (h *handlers) recordStatusRequest(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	if _, err := h.d.Students.RecordRequest(r.Context(), id, version); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.admin.students.requests")
		r.URL.RawQuery = "status=approved"
		w.Header().Set("HX-Replace-Url", "/admin/students/status-requests?status=approved")
		h.renderRequests(w, r, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/students/status-requests?status=recorded&done=recorded")
}

func requestStatus(v web.View, s student.RequestStatus) (string, c.Tone) {
	tone := c.Neutral
	switch s {
	case student.RequestSubmitted:
		tone = c.Warning
	case student.RequestApproved:
		tone = c.Info
	case student.RequestRecorded:
		tone = c.Success
	case student.RequestRejected:
		tone = c.Danger
	case student.RequestReturned:
		tone = c.Warning
	}
	return v.T("web.admin.students.request_status." + string(s)), tone
}

func studentName(p *student.Profile) string {
	if p == nil {
		return "—"
	}
	return p.Person.GivenNames + " " + p.Person.FamilyName
}

func studentMatricule(p *student.Profile) string {
	if p == nil {
		return ""
	}
	return p.Student.Matricule
}

// ---------- documents to review ----------

type documentsPage struct {
	Rows   []student.QueueItem
	Reject *rejectForm
	Notice string
	Alert  string
}

type rejectForm struct {
	Item   student.QueueItem
	Reason string
	Errs   map[string]string
}

func (h *handlers) documentQueue(w http.ResponseWriter, r *http.Request) {
	h.renderDocuments(w, r, http.StatusOK, nil, "")
}

func (h *handlers) renderDocuments(w http.ResponseWriter, r *http.Request, status int, failed *rejectForm, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.documents")
	q := r.URL.Query()
	list, err := h.d.Students.ReviewQueue(ctx, 200)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := documentsPage{Rows: list, Notice: noticeText(v, "students", q.Get("done"), "1"), Alert: alert}
	for _, x := range list {
		if failed != nil && failed.Item.ID == x.ID {
			failed.Item = x
			p.Reject = failed
		} else if failed == nil && q.Get("reject") == x.ID.String() {
			p.Reject = &rejectForm{Item: x, Errs: map[string]string{}}
		}
	}
	web.Render(w, r, status, v, documentsView(v, h.studentsShell(r, v, "documents"), p))
}

// reviewDocument accepts a document, or rejects it with a reason the student reads.
func (h *handlers) reviewDocument(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.documents")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	accept := r.PostFormValue("decision") == "accept"
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	f := &rejectForm{Item: student.QueueItem{Submission: student.Submission{ID: id}}, Reason: reason, Errs: map[string]string{}}
	fail := func(msg string) {
		r.URL.RawQuery = ""
		if accept {
			h.renderDocuments(w, r, http.StatusUnprocessableEntity, nil, msg)
			return
		}
		f.Errs["reason"] = msg
		w.Header().Set("HX-Replace-Url", "/admin/students/documents?reject="+id.String())
		h.renderDocuments(w, r, http.StatusUnprocessableEntity, f, "")
	}
	if !accept && reason == "" {
		fail(v.T("web.admin.students.review.reason_required"))
		return
	}
	if _, err := h.d.Students.ReviewDocument(r.Context(), id, version, accept, reason); err != nil {
		if denied(err) && errCode(err) != "student.own_document" {
			h.problem(w, r, err)
			return
		}
		fail(message(v.Locale, err))
		return
	}
	done := "rejected"
	if accept {
		done = "accepted"
	}
	redirect(w, r, "/admin/students/documents?done="+done)
}

func requirementName(v web.View, x student.QueueItem) string {
	if v.Locale == "fr" && x.NameFR != "" {
		return x.NameFR
	}
	return x.NameEN
}

// ---------- corrections ----------

type correctionsPage struct {
	Status  string
	Rows    []correctionRow
	Decide  *correctionDecision
	Decider bool
	Notice  string
}

type correctionRow struct {
	C       student.Correction
	Student *student.Profile
}

type correctionDecision struct {
	Row  correctionRow
	Note string
	Errs map[string]string
}

func (h *handlers) corrections(w http.ResponseWriter, r *http.Request) {
	h.renderCorrections(w, r, http.StatusOK, nil)
}

func (h *handlers) renderCorrections(w http.ResponseWriter, r *http.Request, status int, failed *correctionDecision) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.corrections")
	q := r.URL.Query()
	p := correctionsPage{Status: q.Get("status"), Notice: noticeText(v, "students", q.Get("done"), "1"), Decider: h.d.Students.CanDecideCorrections(ctx)}
	switch student.CorrectionStatus(p.Status) {
	case student.CorrectionNeedsInfo, student.CorrectionApproved, student.CorrectionRejected:
	default:
		p.Status = string(student.CorrectionSubmitted)
	}
	list, err := h.d.Students.Corrections(ctx, nil, student.CorrectionStatus(p.Status), 100)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	profiles := map[uuid.UUID]*student.Profile{}
	for _, x := range list {
		if _, ok := profiles[x.StudentID]; !ok {
			if pr, err := h.d.Students.GetProfile(ctx, x.StudentID); err == nil {
				profiles[x.StudentID] = &pr
			} else {
				profiles[x.StudentID] = nil
			}
		}
		row := correctionRow{C: x, Student: profiles[x.StudentID]}
		p.Rows = append(p.Rows, row)
		if failed != nil && failed.Row.C.ID == x.ID {
			failed.Row = row
			p.Decide = failed
		} else if failed == nil && q.Get("decide") == x.ID.String() && p.Decider && x.Status == student.CorrectionSubmitted {
			p.Decide = &correctionDecision{Row: row, Errs: map[string]string{}}
		}
	}
	web.Render(w, r, status, v, correctionsView(v, h.studentsShell(r, v, "corrections"), p))
}

// decideCorrection is the Registrar's answer: approve (the record changes), reject, or ask for
// more (both with a note).
func (h *handlers) decideCorrection(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.corrections")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	decision, note := r.PostFormValue("decision"), strings.TrimSpace(r.PostFormValue("note"))
	f := &correctionDecision{Row: correctionRow{C: student.Correction{ID: id}}, Note: note, Errs: map[string]string{}}
	fail := func(msg string) {
		f.Errs["note"] = msg
		r.URL.RawQuery = ""
		w.Header().Set("HX-Replace-Url", "/admin/students/corrections?decide="+id.String())
		h.renderCorrections(w, r, http.StatusUnprocessableEntity, f)
	}
	if decision != "approve" && note == "" {
		fail(v.T("web.admin.students.decide.note_required"))
		return
	}
	if _, err := h.d.Students.DecideCorrection(r.Context(), id, version, decision, note); err != nil {
		if denied(err) && errCode(err) != "student.own_correction" {
			h.problem(w, r, err)
			return
		}
		fail(message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/students/corrections?done=decided")
}

func correctionStatus(v web.View, s student.CorrectionStatus) (string, c.Tone) {
	tone := c.Warning
	switch s {
	case student.CorrectionApproved:
		tone = c.Success
	case student.CorrectionRejected:
		tone = c.Danger
	case student.CorrectionNeedsInfo:
		tone = c.Info
	}
	return v.T("web.admin.students.correction_status." + string(s)), tone
}

func requestKinds(v web.View) []c.Option {
	out := []c.Option{}
	for _, k := range []student.RequestKind{student.KindDefer, student.KindWithdraw, student.KindReturn, student.KindSuspend,
		student.KindReinstate, student.KindExclude, student.KindTransfer} {
		out = append(out, c.Option{Value: string(k), Label: v.T("web.admin.students.kind." + string(k))})
	}
	return out
}

func dateOf(v web.View, t *time.Time) string {
	if t == nil {
		return "—"
	}
	return shortDate(v, *t)
}

func intOr(p *int) string {
	if p == nil {
		return "—"
	}
	return strconv.Itoa(*p)
}
