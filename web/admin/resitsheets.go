package admin

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Results → Resits → a resit sheet (M15, A-21, Paper P5-21 resit marks entry): the
// course's lecturers open it from the resit list and enter each resit mark or ABS, the mark it
// records shows capped; they send it to the HOD, who approves it (recording the marks in the
// published results) or returns it with a comment.

// ResitSheets is what the resit sheet pages need (results.Service).
type ResitSheets interface {
	TaughtResits(ctx context.Context, semester uuid.UUID) ([]results.ResitCourse, error)
	GetResitSheet(ctx context.Context, id uuid.UUID) (results.ResitSheetView, error)
	OpenResitSheet(ctx context.Context, semester, offering uuid.UUID) (results.ResitSheetView, error)
	EnterResitMarks(ctx context.Context, id uuid.UUID, entries []results.ResitEntry) (results.ResitSheetView, error)
	SubmitResitSheet(ctx context.Context, id uuid.UUID, version int) (results.ResitSheetView, error)
	ReturnResitSheet(ctx context.Context, id uuid.UUID, version int, comment string) (results.ResitSheetView, error)
	ApproveResitSheet(ctx context.Context, id uuid.UUID, version int) (results.ResitSheetView, error)
}

const resitSheetsPath = "/admin/resits/sheets"

func resitSheetHref(id uuid.UUID, extra string) string {
	return resitSheetsPath + "/" + id.String() + extra
}

// openResitSheet opens a course's sheet from the resit list (its lecturers).
func (h *handlers) openResitSheet(w http.ResponseWriter, r *http.Request) {
	if h.d.ResitSheets == nil {
		web.NotFound(w, r)
		return
	}
	sem, err1 := uuid.Parse(r.PostFormValue("semester"))
	off, err2 := uuid.Parse(r.PostFormValue("offering"))
	if err1 != nil || err2 != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	s, err := h.d.ResitSheets.OpenResitSheet(r.Context(), sem, off)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	redirect(w, r, resitSheetHref(s.ID, "?done=opened"))
}

type resitSheetPage struct {
	S      results.ResitSheetView
	Values map[string]string // the marks as typed, by student
	Orig   map[string]string // the marks as they stood when the page was opened: a save sends only what changed
	Errs   map[string]string
	Return bool   // the return dialog
	Err    string // its comment error
	Flash  string
	Alert  string
}

func (h *handlers) resitSheetID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.ResitSheets == nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) resitSheet(w http.ResponseWriter, r *http.Request) {
	h.renderResitSheet(w, r, http.StatusOK, resitSheetPage{})
}

func (h *handlers) renderResitSheet(w http.ResponseWriter, r *http.Request, status int, p resitSheetPage) {
	id, ok := h.resitSheetID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.resits.sheet.title")
	s, err := h.d.ResitSheets.GetResitSheet(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.S = s
	if p.Values == nil {
		p.Values, p.Errs = storedResitMarks(s.ResitSheet), map[string]string{}
	}
	if p.Orig == nil {
		p.Orig = storedResitMarks(s.ResitSheet)
	}
	q := r.URL.Query()
	if !p.Return && q.Get("dialog") == "return" && s.Rights.Return {
		p.Return = true
	}
	switch q.Get("done") {
	case "opened", "saved", "submitted", "approved", "returned":
		p.Flash = v.T("web.resits.sheet.flash." + q.Get("done"))
	}
	web.Render(w, r, status, v, resitSheetView(v, h.academicsShell(r, v, "results"), p))
}

// saveResitMarks records the marks as typed (a number, ABS, or blank to clear); with do=submit
// it then sends the sheet to the HOD.
func (h *handlers) saveResitMarks(w http.ResponseWriter, r *http.Request) {
	id, ok := h.resitSheetID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.resits.sheet.title")
	s, err := h.d.ResitSheets.GetResitSheet(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	// Only the rows this lecturer changed are sent, and only if nobody changed them since the page
	// was opened: two lecturers saving the same sheet never undo each other's marks.
	stored := storedResitMarks(s.ResitSheet)
	p := resitSheetPage{Values: map[string]string{}, Orig: map[string]string{}, Errs: map[string]string{}}
	var entries []results.ResitEntry
	for _, l := range s.Lines {
		key := l.StudentID.String()
		if !r.PostForm.Has("m." + key) {
			continue
		}
		raw := strings.TrimSpace(r.PostFormValue("m." + key))
		orig := stored[key]
		if r.PostForm.Has("o." + key) {
			orig = strings.TrimSpace(r.PostFormValue("o." + key))
		}
		p.Values[key], p.Orig[key] = raw, orig
		if sameResitMark(raw, orig) {
			continue // untouched: whatever is stored now stands
		}
		if !sameResitMark(stored[key], orig) {
			p.Errs[key] = strconvReplace(v.T("web.resits.sheet.conflict"), "{mark}", orDash(stored[key]))
			p.Orig[key] = stored[key] // saving again keeps this lecturer's mark
			continue
		}
		e := results.ResitEntry{Student: l.StudentID}
		switch strings.ToUpper(raw) {
		case "":
		case "ABS":
			e.Absent = true
			p.Values[key] = "ABS"
		default:
			t, ok := marks.ParseTenths(raw)
			if !ok || int(t) > s.MarkMax {
				p.Errs[key] = strconvReplace(v.T("web.resits.sheet.range"), "{max}", tenthsInt(s.MarkMax))
				continue
			}
			n := int(t)
			e.Mark = &n
		}
		entries = append(entries, e)
	}
	if len(p.Errs) > 0 {
		h.renderResitSheet(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	if len(entries) > 0 {
		if s, err = h.d.ResitSheets.EnterResitMarks(ctx, id, entries); err != nil {
			h.resitWrite(w, r, id, err, "", p)
			return
		}
	}
	if r.PostFormValue("do") == "submit" {
		_, err = h.d.ResitSheets.SubmitResitSheet(ctx, id, s.Version)
		h.resitWrite(w, r, id, err, "submitted", p)
		return
	}
	redirect(w, r, resitSheetHref(id, "?done=saved"))
}

func (h *handlers) approveResitSheet(w http.ResponseWriter, r *http.Request) {
	id, ok := h.resitSheetID(w, r)
	if !ok {
		return
	}
	_, err := h.d.ResitSheets.ApproveResitSheet(r.Context(), id, formVersion(r))
	h.resitWrite(w, r, id, err, "approved", resitSheetPage{})
}

func (h *handlers) returnResitSheet(w http.ResponseWriter, r *http.Request) {
	id, ok := h.resitSheetID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.resits.sheet.title")
	comment := strings.TrimSpace(r.PostFormValue("comment"))
	if comment == "" {
		w.Header().Set("HX-Replace-Url", resitSheetHref(id, "?dialog=return"))
		h.renderResitSheet(w, r, http.StatusUnprocessableEntity, resitSheetPage{Return: true, Err: v.T("resits.comment_required")})
		return
	}
	_, err := h.d.ResitSheets.ReturnResitSheet(r.Context(), id, formVersion(r), comment)
	h.resitWrite(w, r, id, err, "returned", resitSheetPage{})
}

// resitWrite goes back to the sheet: done, or with the refusal on it.
func (h *handlers) resitWrite(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error, done string, p resitSheetPage) {
	if err == nil {
		redirect(w, r, resitSheetHref(id, "?done="+done))
		return
	}
	if denied(err) && errCode(err) != "resits.own_marks" {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.resits.sheet.title")
	p.Alert = message(v.Locale, err)
	w.Header().Set("HX-Replace-Url", resitSheetHref(id, ""))
	h.renderResitSheet(w, r, http.StatusUnprocessableEntity, p)
}

func resitStatus(v web.View, s results.ResitStatus) (string, c.Tone) {
	tone := map[results.ResitStatus]c.Tone{results.ResitDraft: c.Neutral, results.ResitSubmitted: c.Warning, results.ResitApproved: c.Success}[s]
	return v.T("web.resits.sheet.status." + string(s)), tone
}

// resitOutcome is what a line records, in words: capped, passed, not passed, or absent (the
// first mark stands). The cap grade is the lowest pass a resit gives, so reaching it passes.
func resitOutcome(s results.ResitSheetView, l results.ResitLine) string {
	r := s.Recorded(l)
	switch {
	case l.Absent:
		return "absent"
	case r == nil || s.CapTotal == nil:
		return ""
	case s.Capped(l):
		return "capped"
	case *r >= *s.CapTotal:
		return "passed"
	}
	return "not_passed"
}

func resitCourseTitle(v web.View, s results.ResitSheetView) string {
	t := s.Course.TitleEN
	if v.Locale == "fr" && s.Course.TitleFR != "" {
		t = s.Course.TitleFR
	}
	if t == "" {
		return s.CourseCode
	}
	return t
}

// storedResitMarks is each line's mark as stored, by student: the mark, ABS, or nothing.
func storedResitMarks(s results.ResitSheet) map[string]string {
	out := map[string]string{}
	for _, l := range s.Lines {
		switch {
		case l.Absent:
			out[l.StudentID.String()] = "ABS"
		case l.Mark != nil:
			out[l.StudentID.String()] = tenthsInt(*l.Mark)
		}
	}
	return out
}

// sameResitMark: two marks as typed say the same (78 and 78.0, abs and ABS).
func sameResitMark(a, b string) bool {
	a, b = strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b))
	if a == b {
		return true
	}
	ta, oka := marks.ParseTenths(a)
	tb, okb := marks.ParseTenths(b)
	return oka && okb && ta == tb
}
