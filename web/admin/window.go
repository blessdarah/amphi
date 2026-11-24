package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/registration"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
)

// Students → Semester → Registration (A-17, Paper P4-17): the registration window's progress
// board by programme and level, who hasn't registered and what blocks them, and the exceptions
// queue, where the Registrar lets a student register late (with a last day) and the HOD raises a
// student's credit maximum. Rights are the service's: registration.monitor to follow,
// registration.late.decide and registration.credit.decide to decide.

type windowPage struct {
	Sem       semesterPick
	Board     registration.Board
	Faculties map[uuid.UUID]string // faculty codes
	Pending   int
}

func (h *handlers) windowBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.title")
	p := windowPage{Sem: h.semesters(ctx, r.URL.Query().Get("semester")), Faculties: map[uuid.UUID]string{}}
	if !h.d.Registration.CanFollowWindow(ctx) {
		h.problem(w, r, forbidden())
		return
	}
	if p.Sem.Sel != nil {
		b, err := h.d.Registration.Progress(ctx, p.Sem.Sel.ID)
		if err != nil && !denied(err) {
			h.problem(w, r, err)
			return
		}
		p.Board = b
		for _, n := range b.Pending {
			p.Pending += n
		}
	}
	if s, err := h.d.Units.Structure(ctx, false); err == nil {
		for _, f := range s.Faculties {
			p.Faculties[f.ID] = f.Code
		}
	}
	web.Render(w, r, http.StatusOK, v, windowView(v, h.studentsShell(r, v, "registration"), p))
}

// ---------- who hasn't registered ----------

type notRegisteredPage struct {
	Sem       semesterPick
	Programme string
	Code      string
	Level     int
	Rows      []registration.NotRegisteredRow
}

func (h *handlers) notRegistered(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.not_registered")
	q := r.URL.Query()
	prog, err := uuid.Parse(q.Get("programme"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p := notRegisteredPage{Sem: h.semesters(ctx, q.Get("semester")), Programme: prog.String()}
	p.Level, _ = strconv.Atoi(q.Get("level"))
	var level *int
	if p.Level > 0 {
		level = &p.Level
	}
	if pr, err := h.d.Programmes.Get(ctx, prog); err == nil {
		p.Code = pr.Code
	}
	if p.Sem.Sel != nil {
		if p.Rows, err = h.d.Registration.NotRegistered(ctx, p.Sem.Sel.ID, prog, level); err != nil {
			h.problem(w, r, err)
			return
		}
	}
	web.Render(w, r, http.StatusOK, v, notRegisteredView(v, h.studentsShell(r, v, "registration"), p))
}

// gateText is what blocks a student, in the page's language.
func gateText(v web.View, reason string) string {
	if s := v.T(reason); s != reason {
		return s
	}
	return reason
}

// ---------- the exceptions queue ----------

type exceptionsPage struct {
	Sem    semesterPick
	Kind   string // "", late, over_credit
	Status string // pending, approved, refused
	Rows   []exceptionRow
	Decide *decideForm
	Notice string
}

type exceptionRow struct {
	E      registration.ExceptionView
	Decide bool // the caller decides it
}

type decideForm struct {
	E     registration.ExceptionView
	Until string
	Note  string
	Errs  map[string]string
	Alert string
}

func (h *handlers) exceptions(w http.ResponseWriter, r *http.Request) {
	h.renderExceptions(w, r, http.StatusOK, nil)
}

func (h *handlers) renderExceptions(w http.ResponseWriter, r *http.Request, status int, failed *decideForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.exceptions")
	q := r.URL.Query()
	p := exceptionsPage{Sem: h.semesters(ctx, q.Get("semester")), Kind: q.Get("kind"), Status: q.Get("status"),
		Notice: noticeText(v, "window", q.Get("done"), "1")}
	if p.Status != "approved" && p.Status != "refused" {
		p.Status = "pending"
	}
	if p.Kind != "late" && p.Kind != "over_credit" {
		p.Kind = ""
	}
	if p.Sem.Sel != nil {
		f := registration.ExceptionFilter{SemesterID: p.Sem.Sel.ID}
		st := registration.ExceptionStatus(p.Status)
		f.Status = &st
		if p.Kind != "" {
			k := registration.ExceptionKind(p.Kind)
			f.Kind = &k
		}
		list, err := h.d.Registration.ListExceptions(ctx, f)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		for _, e := range list {
			row := exceptionRow{E: e, Decide: e.Status == registration.ExceptionPending && h.d.Registration.CanDecideException(ctx, e.Kind, e.DepartmentID)}
			p.Rows = append(p.Rows, row)
			if row.Decide && failed == nil && q.Get("decide") == e.ID.String() {
				p.Decide = &decideForm{E: e, Errs: map[string]string{}}
				if e.Kind == registration.ExceptionLate && p.Sem.Sel != nil {
					p.Decide.Until = time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
				}
			}
			if failed != nil && failed.E.ID == e.ID {
				failed.E = e
				p.Decide = failed
			}
		}
	}
	web.Render(w, r, status, v, exceptionsView(v, h.studentsShell(r, v, "registration"), p))
}

// decideExceptionPost is the decider's answer: approve (a late registration needs its last day)
// or refuse with a note the student reads.
func (h *handlers) decideExceptionPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.window.exceptions")
	sem := r.PostFormValue("semester")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	f := &decideForm{E: registration.ExceptionView{Exception: registration.Exception{ID: id}}, Until: r.PostFormValue("until"),
		Note: strings.TrimSpace(r.PostFormValue("note")), Errs: map[string]string{}}
	in := registration.DecideInput{Approve: r.PostFormValue("decision") == "approve", Note: f.Note}
	back := withQuery("/admin/registration/exceptions", "semester", sem, "decide", id.String())
	fail := func() {
		r.URL.RawQuery = url.Values{"semester": {sem}}.Encode()
		w.Header().Set("HX-Replace-Url", back)
		h.renderExceptions(w, r, http.StatusUnprocessableEntity, f)
	}
	if in.Approve && f.Until != "" {
		t, err := time.Parse(time.DateOnly, f.Until)
		if err != nil {
			f.Errs["untilOn"] = v.T("web.admin.window.decide.until_invalid")
			fail()
			return
		}
		in.UntilOn = &t
	}
	if !in.Approve && f.Note == "" {
		f.Errs["note"] = v.T("web.admin.window.decide.note_required")
		fail()
		return
	}
	if _, err := h.d.Registration.DecideException(ctx, id, version, in); err != nil {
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
	redirect(w, r, withQuery("/admin/registration/exceptions", "semester", sem, "done", "decided"))
}

// ---------- shown on the pages ----------

// phaseText is where the window stands: Open, Closed, Add/drop open …
func phaseText(v web.View, ph registration.Phase) (string, c.Tone) {
	switch ph {
	case registration.PhaseRegistration, registration.PhaseAddDrop:
		return v.T("web.admin.window.phase." + string(ph)), c.Success
	case registration.PhaseNotYet, registration.PhaseBetween:
		return v.T("web.admin.window.phase." + string(ph)), c.Info
	}
	return v.T("web.admin.window.phase.closed"), c.Neutral
}

func pct(n, of int) int {
	if of == 0 {
		return 0
	}
	return n * 100 / of
}

func windowFigures(v web.View, p windowPage) []c.Figure {
	t := p.Board.Totals
	return []c.Figure{
		{Label: v.T("web.admin.window.fig.registered"), Value: strconv.Itoa(pct(t.Registered, t.Enrolled)) + "%",
			Unit: strconvReplace(v.T("web.admin.window.fig.of"), "{k}", strconv.Itoa(t.Registered), "{n}", strconv.Itoa(t.Enrolled)),
			Bars: []c.Bar{{Percent: pct(t.Registered, t.Enrolled)}, {Percent: pct(t.Draft, t.Enrolled), Light: true}}},
		{Label: v.T("web.admin.window.fig.draft"), Value: strconv.Itoa(t.Draft), Note: v.T("web.admin.window.fig.draft_note")},
		{Label: v.T("web.admin.window.fig.not_started"), Value: strconv.Itoa(t.NotStarted), NoteTone: warnIf(t.NotStarted > 0),
			Note: v.T("web.admin.window.fig.not_started_note")},
		{Label: v.T("web.admin.window.fig.pending"), Value: strconv.Itoa(p.Pending), NoteTone: warnIf(p.Pending > 0),
			Note: strconvReplace(v.T("web.admin.window.fig.pending_note"), "{late}", strconv.Itoa(p.Board.Pending[registration.ExceptionLate]),
				"{credit}", strconv.Itoa(p.Board.Pending[registration.ExceptionOverCredit]))},
	}
}

func warnIf(b bool) c.Tone {
	if b {
		return c.Warning
	}
	return ""
}

func levelText(v web.View, level int) string {
	return strconvReplace(v.T("web.admin.window.level"), "{n}", strconv.Itoa(level))
}

func exceptionKindText(v web.View, e registration.Exception) string {
	if e.Kind == registration.ExceptionOverCredit && e.Credits != nil {
		return count(v.T("web.admin.window.kind.over_credit_n"), *e.Credits)
	}
	return v.T("web.admin.window.kind." + string(e.Kind))
}

func exceptionStatus(v web.View, e registration.Exception) (string, c.Tone) {
	switch e.Status {
	case registration.ExceptionApproved:
		return v.T("web.admin.window.status.approved"), c.Success
	case registration.ExceptionRefused:
		return v.T("web.admin.window.status.refused"), c.Danger
	}
	return v.T("web.admin.window.status.pending"), c.Warning
}

func boardBack(p semesterPick) string { return withQuery("/admin/registration", "semester", p.ID()) }

func exceptionsBack(p exceptionsPage, more ...string) string {
	return withQuery("/admin/registration/exceptions", append([]string{"semester", p.Sem.ID(), "kind", p.Kind, "status", showParamPending(p.Status)}, more...)...)
}

func showParamPending(s string) string {
	if s == "pending" {
		return ""
	}
	return s
}

// forbidden is the 403 for a page whose service has no list to refuse with.
func forbidden() error { return apperr.Forbidden() }
