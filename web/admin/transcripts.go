package admin

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Results → Transcripts (M16, A-21, Paper P5-21): the Registrar's queue of
// transcript and attestation requests, recording one for a student, the request with what the
// document would say if issued now, issuing it with a verification code (refused while a hold
// blocks transcripts, BR-FIN-002), cancelling and reissuing it (the old code is revoked,
// BR-LIFE-006); and the semester's resit list from published results (BR-ASSESS-005).

// Transcripts is what the pages need of the transcripts module (transcript.Service).
type Transcripts interface {
	Requests(ctx context.Context, queue string, student *uuid.UUID) ([]transcript.Row, error)
	Get(ctx context.Context, id uuid.UUID) (transcript.View, error)
	FindStudents(ctx context.Context, query string, limit int) ([]transcript.Student, error)
	Create(ctx context.Context, in transcript.NewRequestInput) (transcript.View, error)
	Issue(ctx context.Context, id uuid.UUID, version int) (transcript.View, error)
	Cancel(ctx context.Context, id uuid.UUID, version int, reason string) (transcript.View, error)
	Reissue(ctx context.Context, id uuid.UUID, version int, reason string) (transcript.View, error)
}

// Resits is the resit list of the results module (results.Service).
type Resits interface {
	Resits(ctx context.Context, semester uuid.UUID) ([]results.ResitCourse, error)
}

const transcriptsPath = "/admin/transcripts"

var transcriptQueues = []string{transcript.QueueOpen, transcript.QueueHeld, transcript.QueueIssued, transcript.QueueCancelled}

// ---------- the queue (P5-21 transcript requests queue) ----------

type transcriptsQueue struct {
	Queue    string
	Rows     []transcript.Row
	Tabs     []c.Tab
	ViewTabs []c.Tab
	Ready    int // open requests that can be issued now
	New      *requestForm
	Flash    string
}

// requestForm is the New request drawer as typed: the student found and chosen, what they asked for.
type requestForm struct {
	Q        string
	Found    []transcript.Student
	Searched bool
	Student  string // chosen
	Name     string
	Kind     string
	Copies   string
	Language string
	Note     string
	Errs     map[string]string
	Alert    string
}

func (h *handlers) transcriptsQueue(w http.ResponseWriter, r *http.Request) {
	h.renderTranscripts(w, r, http.StatusOK, nil)
}

func (h *handlers) renderTranscripts(w http.ResponseWriter, r *http.Request, status int, form *requestForm) {
	if h.d.Transcripts == nil {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.transcripts.title")
	q := r.URL.Query()
	p := transcriptsQueue{Queue: q.Get("queue")}
	if !slices.Contains(transcriptQueues, p.Queue) {
		p.Queue = transcript.QueueOpen
	}
	all, err := h.d.Transcripts.Requests(r.Context(), "", nil)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	counts := map[string]int{}
	for _, row := range all {
		qu := rowQueue(row)
		counts[qu]++
		if qu == p.Queue {
			p.Rows = append(p.Rows, row)
		}
	}
	p.Ready = counts[transcript.QueueOpen]
	for _, qu := range transcriptQueues {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.transcripts.queue." + qu), Href: transcriptsPath + "?queue=" + qu,
			Count: strconv.Itoa(counts[qu]), Active: p.Queue == qu})
	}
	p.ViewTabs = h.resultsTabs(v, "transcripts", "")
	switch {
	case form != nil:
		p.New = form
	case q.Get("new") == "1":
		p.New = &requestForm{Kind: string(transcript.KindTranscript), Copies: "1", Language: v.Locale, Errs: map[string]string{}}
	}
	if q.Get("done") == "cancelled" {
		p.Flash = v.T("web.transcripts.flash.cancelled")
	}
	web.Render(w, r, status, v, transcriptsView(v, h.academicsShell(r, v, "results"), p))
}

// rowQueue is the queue a request sits in.
func rowQueue(row transcript.Row) string {
	switch {
	case row.ReissueDue: // a grade changed: the Registry has work to do again
		return transcript.QueueOpen
	case row.Status == transcript.StatusIssued:
		return transcript.QueueIssued
	case row.Status == transcript.StatusCancelled:
		return transcript.QueueCancelled
	}
	if row.Held {
		return transcript.QueueHeld
	}
	return transcript.QueueOpen
}

// newRequest reads the New request drawer: a search keeps it open with the students found;
// otherwise the request is recorded and opens.
func (h *handlers) newRequest(w http.ResponseWriter, r *http.Request) {
	if h.d.Transcripts == nil {
		web.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.transcripts.title")
	vals := r.PostForm
	f := &requestForm{Q: strings.TrimSpace(vals.Get("q")), Student: vals.Get("student"), Name: vals.Get("name"), Kind: vals.Get("kind"),
		Copies: strings.TrimSpace(vals.Get("copies")), Language: vals.Get("language"), Note: strings.TrimSpace(vals.Get("note")),
		Errs: map[string]string{}}
	back := transcriptsPath + "?new=1"
	if vals.Get("do") == "search" {
		f.Searched = true
		if f.Q != "" {
			found, err := h.d.Transcripts.FindStudents(ctx, f.Q, 8)
			if err != nil {
				h.problem(w, r, err)
				return
			}
			f.Found = found
		}
		w.Header().Set("HX-Replace-Url", back)
		h.renderTranscripts(w, r, http.StatusOK, f)
		return
	}
	in := transcript.NewRequestInput{Kind: transcript.Kind(f.Kind), Language: f.Language, Note: f.Note}
	student, err := uuid.Parse(f.Student)
	if err != nil {
		f.Errs["student"] = v.T("web.transcripts.new.student_required")
	}
	copies, err := strconv.Atoi(f.Copies)
	if err != nil || copies < 1 || copies > 10 {
		f.Errs["copies"] = v.T("web.transcripts.new.copies_range")
	}
	if len(f.Errs) == 0 {
		in.Student, in.Copies = student, copies
		d, err := h.d.Transcripts.Create(ctx, in)
		if err == nil {
			redirect(w, r, transcriptsPath+"/"+d.ID.String()+"?done=requested")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", back)
	h.renderTranscripts(w, r, http.StatusUnprocessableEntity, f)
}

// ---------- one request (P5-21 transcript preview, issue, fee hold) ----------

type requestPage struct {
	R       transcript.View
	Dialog  string // issue, cancel, reissue
	Shut    bool   // after a refused write: the refusal shows on the page, no dialog
	Reason  string
	Err     string
	Flash   string
	Alert   string
	Checks  []requestCheck
	Current *transcript.Document // the document in force
}

type requestCheck struct {
	Code string
	OK   bool
}

func (h *handlers) requestID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Transcripts == nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) documentRequest(w http.ResponseWriter, r *http.Request) {
	h.renderRequest(w, r, http.StatusOK, requestPage{})
}

func (h *handlers) renderRequest(w http.ResponseWriter, r *http.Request, status int, p requestPage) {
	id, ok := h.requestID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.transcripts.title")
	d, err := h.d.Transcripts.Get(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.R = d
	q := r.URL.Query()
	if p.Dialog == "" && !p.Shut {
		switch dl := q.Get("dialog"); {
		case dl == "issue" && d.Rights.Issue, dl == "cancel" && d.Rights.Cancel, dl == "reissue" && d.Rights.Reissue:
			p.Dialog = dl
		}
	}
	switch q.Get("done") {
	case "requested", "issued", "reissued":
		p.Flash = v.T("web.transcripts.flash." + q.Get("done"))
	}
	for i := range d.Documents {
		if d.Documents[i].Status != transcript.DocRevoked { // in force, or superseded and due a reissue
			p.Current = &d.Documents[i]
			break
		}
	}
	if d.Status == transcript.StatusRequested {
		p.Checks = []requestCheck{{Code: "hold", OK: !d.Held}}
		if d.Kind == transcript.KindTranscript {
			p.Checks = append(p.Checks, requestCheck{Code: "results", OK: len(d.Content.Semesters) > 0})
		}
		p.Checks = append(p.Checks, requestCheck{Code: "student", OK: d.Content.Matricule != ""})
	}
	web.Render(w, r, status, v, requestView(v, h.academicsShell(r, v, "results"), p))
}

func requestHref(id uuid.UUID, extra string) string {
	return transcriptsPath + "/" + id.String() + extra
}

// issueRequest issues the document: frozen content, a new verification code.
func (h *handlers) issueRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requestID(w, r)
	if !ok {
		return
	}
	_, err := h.d.Transcripts.Issue(r.Context(), id, formVersion(r))
	h.afterRequestWrite(w, r, id, err, "", "issued")
}

func (h *handlers) cancelRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requestID(w, r)
	if !ok {
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	if reason == "" {
		v := web.NewView(r, "web.transcripts.title")
		w.Header().Set("HX-Replace-Url", requestHref(id, "?dialog=cancel"))
		h.renderRequest(w, r, http.StatusUnprocessableEntity, requestPage{Dialog: "cancel", Err: v.T("web.transcripts.reason_required")})
		return
	}
	_, err := h.d.Transcripts.Cancel(r.Context(), id, formVersion(r), reason)
	if err == nil {
		redirect(w, r, transcriptsPath+"?queue=cancelled&done=cancelled")
		return
	}
	h.afterRequestWrite(w, r, id, err, reason, "")
}

func (h *handlers) reissueRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requestID(w, r)
	if !ok {
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	if reason == "" {
		v := web.NewView(r, "web.transcripts.title")
		w.Header().Set("HX-Replace-Url", requestHref(id, "?dialog=reissue"))
		h.renderRequest(w, r, http.StatusUnprocessableEntity, requestPage{Dialog: "reissue", Err: v.T("web.transcripts.reason_required")})
		return
	}
	_, err := h.d.Transcripts.Reissue(r.Context(), id, formVersion(r), reason)
	h.afterRequestWrite(w, r, id, err, reason, "reissued")
}

// afterRequestWrite goes back to the request: done, or with the refusal in the dialog (a hold,
// no results, a stale version), or the access problem.
func (h *handlers) afterRequestWrite(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error, reason, done string) {
	if err == nil {
		redirect(w, r, requestHref(id, "?done="+done))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.transcripts.title")
	w.Header().Set("HX-Replace-Url", requestHref(id, ""))
	h.renderRequest(w, r, http.StatusUnprocessableEntity, requestPage{Alert: message(v.Locale, err), Reason: reason, Shut: true})
}

// ---------- the resit list (P5-21 resit list generated) ----------

type resitsPage struct {
	Sem      semesterPick
	Rows     []results.ResitCourse
	SemTabs  []c.Tab
	ViewTabs []c.Tab
	Students int // distinct
	Due      int64
	Open     *results.ResitCourse // the course drawer
	Teaches  map[uuid.UUID]bool   // courses the caller teaches: they open and fill the resit sheet
}

func (h *handlers) resitList(w http.ResponseWriter, r *http.Request) {
	if h.d.Resits == nil {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.resits.title")
	q := r.URL.Query()
	p := resitsPage{Sem: h.semesters(ctx, q.Get("semester"))}
	if p.Sem.Sel != nil {
		rows, err := h.d.Resits.Resits(ctx, p.Sem.Sel.ID)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		p.Rows = rows
	}
	p.Teaches = map[uuid.UUID]bool{}
	if p.Sem.Sel != nil && h.d.ResitSheets != nil { // lecturers don't read the faculty's results: their own courses
		taught, err := h.d.ResitSheets.TaughtResits(ctx, p.Sem.Sel.ID)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		for _, t := range taught {
			p.Teaches[t.OfferingID] = true
			if !slices.ContainsFunc(p.Rows, func(rc results.ResitCourse) bool { return rc.OfferingID == t.OfferingID }) {
				p.Rows = append(p.Rows, t)
			}
		}
	}
	seen := map[uuid.UUID]bool{}
	for i, rc := range p.Rows {
		p.Due += rc.Fee * int64(len(rc.Students))
		for _, s := range rc.Students {
			seen[s.ID] = true
		}
		if rc.OfferingID.String() == q.Get("course") {
			p.Open = &p.Rows[i]
		}
	}
	p.Students = len(seen)
	p.ViewTabs = h.resultsTabs(v, "resits", p.Sem.ID())
	for _, s := range p.Sem.List {
		name := s.NameEN
		if v.Locale == "fr" {
			name = s.NameFR
		}
		p.SemTabs = append(p.SemTabs, c.Tab{Label: name, Href: "/admin/resits?semester=" + s.ID.String(), Active: p.Sem.Sel != nil && p.Sem.Sel.ID == s.ID})
	}
	web.Render(w, r, http.StatusOK, v, resitsView(v, h.academicsShell(r, v, "results"), p))
}

// ---------- words the templates share ----------

// resultsTabs switch between the views of Results: marks sheets, juries, resits, transcripts.
func (h *handlers) resultsTabs(v web.View, active, sem string) []c.Tab {
	q := ""
	if sem != "" {
		q = "?semester=" + url.QueryEscape(sem)
	}
	tabs := []c.Tab{
		{Label: v.T("web.results.view.sheets"), Href: "/admin/marks" + q, Active: active == "sheets"},
		{Label: v.T("web.results.view.juries"), Href: "/admin/results" + q, Active: active == "juries"},
	}
	if h.d.Resits != nil {
		tabs = append(tabs, c.Tab{Label: v.T("web.results.view.resits"), Href: "/admin/resits" + q, Active: active == "resits"})
	}
	if h.d.Appeals != nil {
		tabs = append(tabs, c.Tab{Label: v.T("web.results.view.appeals"), Href: appealsPath, Active: active == "appeals"})
	}
	if h.d.Transcripts != nil {
		tabs = append(tabs, c.Tab{Label: v.T("web.results.view.transcripts"), Href: transcriptsPath, Active: active == "transcripts"})
	}
	return tabs
}

func documentKind(v web.View, k transcript.Kind) string {
	return v.T("web.transcripts.kind." + string(k))
}

// copiesText: "2 copies · English".
func copiesText(v web.View, r transcript.Request) string {
	key := "web.transcripts.copies"
	if r.Copies == 1 {
		key = "web.transcripts.copy"
	}
	return strconvReplace(v.T(key), "{n}", strconv.Itoa(r.Copies)) + " · " + v.T("web.transcripts.language."+r.Language)
}

func docRequestStatus(v web.View, r transcript.Request, held bool) (string, c.Tone) {
	switch {
	case r.ReissueDue:
		return v.T("web.transcripts.status.reissue_due"), c.Warning
	case r.Status == transcript.StatusIssued:
		return v.T("web.transcripts.status.issued"), c.Info
	case r.Status == transcript.StatusCancelled:
		return v.T("web.transcripts.status.cancelled"), c.Neutral
	case held:
		return v.T("web.transcripts.status.held"), c.Danger
	}
	return v.T("web.transcripts.status.ready"), c.Success
}

func issuedStatus(v web.View, d transcript.Document) (string, c.Tone) {
	switch d.Status {
	case transcript.DocValid:
		return v.T("web.transcripts.doc.valid"), c.Success
	case transcript.DocSuperseded:
		return v.T("web.transcripts.doc.superseded"), c.Warning
	}
	return v.T("web.transcripts.doc.revoked"), c.Neutral
}

func contentProgramme(v web.View, ct transcript.Content) string {
	if v.Locale == "fr" && ct.ProgrammeFR != "" {
		return ct.ProgrammeFR
	}
	return ct.ProgrammeEN
}

func semesterName(v web.View, s transcript.Semester) string {
	n := s.NameEN
	if v.Locale == "fr" && s.NameFR != "" {
		n = s.NameFR
	}
	return s.Year + " · " + n + " · L" + strconv.Itoa(s.Level)
}

func lineTitle(v web.View, co transcript.Course) string {
	if v.Locale == "fr" && co.TitleFR != "" {
		return co.TitleFR
	}
	return co.TitleEN
}

func lineMark(co transcript.Course) string {
	if co.Total == nil {
		return "—"
	}
	return tenthsInt(*co.Total)
}

func linePoint(co transcript.Course) string {
	if co.Point == nil {
		return "—"
	}
	return strconv.FormatFloat(*co.Point, 'f', 1, 64)
}

// lineLetter marks a course validated by compensation "(V)", as the transcript's key says.
func lineLetter(co transcript.Course) string {
	if co.Outcome == "compensated" {
		return co.Letter + " (V)"
	}
	return co.Letter
}

func resitTitle(v web.View, rc results.ResitCourse) string {
	if v.Locale == "fr" && rc.TitleFR != "" {
		return rc.TitleFR
	}
	return rc.TitleEN
}

func resitMark(s results.ResitStudent) string {
	if s.Total == nil {
		return "—"
	}
	return tenthsInt(*s.Total)
}

// counted is a count in words, singular for one: key, or key+"_one" ("1 student", "2 students").
func counted(v web.View, key string, n int) string {
	if n == 1 {
		key += "_one"
	}
	return strconvReplace(v.T(key), "{n}", strconv.Itoa(n))
}
