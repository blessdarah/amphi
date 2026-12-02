package student

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/gate"
	m07 "unisys/internal/lifecycle/registration"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Course registration (Student flows S-10, S-11; Paper "S03-W01…W08" on Student S1 · Every
// semester) under Courses → Registration:
//
//   - /courses/registration: the gates first (window closed with its dates, not enrolled, a
//     registration hold with "Pay instalment"), then the draft prefilled with the locked
//     required courses, the credit counter and the electives to add; once registered, the list,
//     the reference, add/drop and the change history.
//   - /courses/registration/review → submit → /courses/registration/done (the reference).
//   - /courses/registration/change → /change/review (the diff: + added, − dropped) → confirm.
//   - /courses/registration/requests: ask to register late or for more credits; my requests.
//
// Every rule is the registration service's (the same as /v1/me/registration…); the pages only
// show what it answers, its errors next to the course concerned.

const regPath = "/courses/registration"

// regPage is what every registration screen shows.
type regPage struct {
	Frame     homePage
	Crumb     string // "Courses · 2026/27 First semester"
	Title     string
	Sub       string
	Status    string // "", draft or registered
	StatusLbl string
	Closes    string // "Closes Wed 30 Sep · 6 days"
	RegID     string
	Version   int
	Gates     []gateView
	Lines     []lineView
	Total     int
	Min, Max  int
	Meter     int    // the counter's fill, in 5% steps
	MinMark   int    // where the minimum sits on it, in 5% steps
	Range     string // "below", "in", "above"
	Still     string // "Still needed: 6 credits"
	Electives []offerView
	Missing   string // required courses not offered yet
	Changes   []changeView
	Editable  bool // the draft can change (the registration window, or a late registration, is open)
	CanSubmit bool // nothing blocks submitting
	CanChange bool // registered, and the add/drop window is open
	Reference string
	When      string // "Registered on Tue 22 Sep 2026"
	LateUntil string
	Error     string // a problem not about one course
	Notice    string // e.g. "Your changes are saved"
	Key       string // review: the Idempotency-Key, one per review page
	// add/drop
	Adds  []offerView // the change set's additions (diff review)
	Drops []lineView  // its drops
	After int         // credits after the change
	Query string      // the change set as a query, to go back and edit it

	ChangesPager *c.PagerProps // pages the history; nil when it fits on one page
}

type gateView struct {
	Title  string
	Body   string
	Action string // "Pay instalment"
	Href   string
	Help   string // "Need help?": a request to the office the gate's category names (M27)
}

type lineView struct {
	OfferingID string
	Code       string
	Title      string
	Group      string
	Kind       string // required, carry_over, elective
	KindLbl    string
	Schedule   string
	Lecturers  string
	Credits    int
	Locked     bool
	Closed     bool // the offering was withdrawn since
	Drop       bool // add/drop: ticked to drop
	Error      string
}

type offerView struct {
	ID        string
	Code      string
	Title     string
	Group     string
	Kind      string
	KindLbl   string
	Schedule  string
	Lecturers string
	Seats     string // "12 seats left", "No limit", "Full"
	Credits   int
	Full      bool
	Switch    bool // another group of a course already on the registration
	Add       bool // add/drop: ticked to add
	Error     string
}

type changeView struct {
	When    string
	Added   []string
	Dropped []string
	Credits string
}

// requestsPage is the late-registration and over-credit page.
type requestsPage struct {
	Frame    homePage
	Items    []requestView
	Pager    *c.PagerProps // nil: the requests fit on one page
	Notice   string
	Kind     string // the form with a problem
	Reason   string
	Credits  string
	Error    string
	ErrField string // reason or credits
}

type requestView struct {
	Kind, Status, Tone, Reason, Detail, Asked, Note string
}

// ---------- the main page ----------

func (h *handlers) registration(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	notice := ""
	switch {
	case q.Get("changed") != "":
		notice = "web.student.registration.changed"
	case q.Get("saved") != "":
		notice = "web.student.registration.saved"
	}
	h.renderMain(w, r, http.StatusOK, notice, "", nil)
}

// renderMain shows the registration as it stands; err, when set, sits next to the offering
// failed (an add or a removal) or above the list.
func (h *handlers) renderMain(w http.ResponseWriter, r *http.Request, status int, notice, failed string, err error) {
	v := web.NewView(r, "web.student.registration.title")
	frame, ok := h.courseFrame(r.Context(), v)
	if !ok {
		web.NotFound(w, r)
		return
	}
	mv, merr := h.d.Registration.MyRegistration(r.Context())
	if merr != nil {
		h.regProblem(w, r, v, frame, merr)
		return
	}
	p := h.page(r.Context(), v, frame, mv)
	if notice != "" {
		p.Notice = v.T(notice)
	}
	attach(v, &p, failed, err)
	pageChanges(v, listOf(r, regPath, ""), &p)
	web.Render(w, r, status, v, registrationView(v, p))
}

// pageChanges cuts the add/drop history (newest first) to the page; its pager shows only when
// the history runs past one page. Pure, for the render tests.
func pageChanges(v web.View, l list, p *regPage) {
	all := p.Changes
	p.Changes = web.Slice(&l.Table, all)
	if l.pages(len(all)) {
		pg := l.pager(v, len(all), len(p.Changes))
		p.ChangesPager = &pg
	}
}

// page builds the screen from the student's registration and what they may add.
func (h *handlers) page(ctx context.Context, v web.View, frame homePage, mv m07.MyView) regPage {
	today := dash.Today(dash.Now(ctx, h.d.Clock))
	p := regPage{Frame: frame, Title: v.T("web.student.registration.title"), Total: mv.Total, Status: "",
		Crumb: join(v.T("web.student.shell.courses"), mv.Semester.YearCode+" "+mv.Semester.Name(v.Locale))}
	var snap m07.Snapshot
	if mv.Registration != nil {
		snap, _ = h.d.Registration.MySnapshot(ctx) // the electives; the page still shows the draft without them
	}
	names := lecturerNames(snap)
	if r := mv.Registration; r != nil {
		p.RegID, p.Version, p.Status, p.Min, p.Max = r.ID.String(), r.Version, string(r.Status), r.Credits.Min, r.Credits.Max
		p.Reference = r.Reference
		if r.RegisteredAt != nil {
			p.When = strings.ReplaceAll(v.T("web.student.registration.registered_on"), "{date}", dash.LongDate(v, *r.RegisteredAt))
		}
	}
	if snap.Credits.Max > 0 && p.Status == string(m07.StatusDraft) {
		p.Min, p.Max = snap.Credits.Min, snap.Credits.Max // an over-credit approval raises the maximum at once
	}
	onReg := map[uuid.UUID]bool{}
	courses := map[uuid.UUID]bool{}
	for _, l := range mv.Lines {
		onReg[l.OfferingID], courses[l.CourseID] = true, true
		p.Lines = append(p.Lines, lineFrom(v, l, names))
	}
	for _, o := range snap.Offerings {
		if !onReg[o.ID] {
			p.Electives = append(p.Electives, offerFrom(v, o, courses[o.CourseID]))
		}
	}
	if len(mv.MissingRequired) > 0 {
		p.Missing = strings.ReplaceAll(v.T("web.student.registration.missing"), "{courses}", strings.Join(mv.MissingRequired, ", "))
	}
	if mv.LateUntil != nil {
		p.LateUntil = strings.ReplaceAll(v.T("web.student.registration.late_until"), "{date}", dash.ShortDate(v, *mv.LateUntil))
	}
	windowClosed := false
	for _, g := range mv.Eligibility.Blocked {
		if g.Code == string(gate.WindowClosed) {
			windowClosed = true
		}
		gv := gateFrom(v, g, mv, p.Status)
		if h.helpOn(ctx) {
			gv.Help = "/help/new?gate=registration&action=register&reason=" + url.QueryEscape(g.Code)
		}
		p.Gates = append(p.Gates, gv)
	}
	p.meter(v)

	switch {
	case mv.Registration == nil:
		p.Sub = v.T("web.student.registration.sub.closed")
		if mv.Phase == m07.PhaseNotYet {
			p.Sub = v.T("web.student.registration.sub.not_yet")
		}
	case p.Status == string(m07.StatusDraft):
		p.StatusLbl = v.T("web.student.registration.status.draft")
		p.Editable = !windowClosed
		p.CanSubmit = mv.Eligibility.Allowed
		p.Sub = v.T("web.student.registration.sub.draft")
		if !p.Editable {
			p.Sub = v.T("web.student.registration.sub.draft_closed")
		}
		if per := mv.Semester.Registration; per != nil && p.Editable && !today.After(per.EndsOn) {
			days := dash.DaysLeft(today, per.EndsOn)
			p.Closes = strings.NewReplacer("{date}", dash.ShortDate(v, per.EndsOn), "{n}", strconv.Itoa(days)).
				Replace(v.T(plural(days, "web.student.registration.closes_day", "web.student.registration.closes_days")))
		}
	default:
		p.StatusLbl = v.T("web.student.registration.status.registered")
		p.Title = v.T("web.student.registration.title_registered")
		p.CanChange = mv.Eligibility.Allowed
		p.Sub = v.T("web.student.registration.sub.registered")
		if p.CanChange {
			p.Sub = v.T("web.student.registration.sub.add_drop")
		}
		codes := offeringCodes(snap, mv)
		for _, c := range mv.Changes {
			cv := changeView{When: dash.LongDate(v, c.ChangedAt.In(today.Location())),
				Credits: strings.ReplaceAll(v.T("web.student.registration.history.after"), "{n}", strconv.Itoa(c.CreditsAfter))}
			for _, id := range c.Added {
				cv.Added = append(cv.Added, codes[id])
			}
			for _, id := range c.Dropped {
				cv.Dropped = append(cv.Dropped, codes[id])
			}
			p.Changes = append(p.Changes, cv)
		}
		slices.Reverse(p.Changes) // newest first
	}
	return p
}

// meter is the credit counter: the fill, where the minimum sits, and what is still needed.
func (p *regPage) meter(v web.View) {
	if p.Max <= 0 {
		return
	}
	p.Meter, p.MinMark = roundPct(p.Total*100/p.Max), roundPct(p.Min*100/p.Max)
	switch {
	case p.Total < p.Min:
		p.Range = "below"
		p.Still = strings.ReplaceAll(v.T("web.student.registration.credits.still"), "{n}", strconv.Itoa(p.Min-p.Total))
	case p.Total > p.Max:
		p.Range = "above"
		p.Still = strings.ReplaceAll(v.T("web.student.registration.credits.over"), "{n}", strconv.Itoa(p.Total-p.Max))
	default:
		p.Range = "in"
		p.Still = v.T("web.student.registration.credits.in")
	}
}

func lineFrom(v web.View, l m07.LineView, names map[uuid.UUID]string) lineView {
	lv := lineView{OfferingID: l.OfferingID.String(), Credits: l.Credits, Kind: string(l.Kind), Locked: l.Locked,
		KindLbl: v.T("web.student.registration.kind." + string(l.Kind)), Closed: true}
	if o := l.Offering; o != nil {
		lv.Code, lv.Title, lv.Group = o.CourseCode, o.Title(v.Locale), o.Group
		lv.Schedule, lv.Lecturers = schedule(v, o.Slots), lecturers(o.Lecturers, names)
		lv.Closed = o.Status != m07.OfferingApproved
	}
	return lv
}

func offerFrom(v web.View, o m07.SnapshotOffering, sw bool) offerView {
	ov := offerView{ID: o.ID.String(), Code: o.CourseCode, Title: o.Title(v.Locale), Group: o.Group, Kind: string(o.Kind),
		KindLbl: v.T("web.student.registration.kind." + string(o.Kind)), Schedule: schedule(v, o.Slots), Credits: o.Credits, Switch: sw}
	ov.Lecturers = lecturers(o.Offering.Lecturers, o.Lecturers)
	switch left := o.SeatsLeft(); {
	case left == nil:
		ov.Seats = v.T("web.student.registration.seats.any")
	case *left == 0:
		ov.Seats, ov.Full = v.T("web.student.registration.seats.full"), true
	default:
		ov.Seats = strings.ReplaceAll(v.T(plural(*left, "web.student.registration.seats.left_one", "web.student.registration.seats.left")),
			"{n}", strconv.Itoa(*left))
	}
	return ov
}

func lecturerNames(s m07.Snapshot) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, o := range s.Offerings {
		for id, n := range o.Lecturers {
			out[id] = n
		}
	}
	return out
}

func lecturers(ids []uuid.UUID, names map[uuid.UUID]string) string {
	var out []string
	for _, id := range ids {
		if n := names[id]; n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, ", ")
}

// schedule is "Mon 08:00–10:00 · Wed 10:00–12:00".
func schedule(v web.View, slots []m07.Slot) string {
	var out []string
	for _, s := range slots {
		out = append(out, dayName(v, s.Day)+" "+m07.FormatClock(s.Start)+"–"+m07.FormatClock(s.End))
	}
	return strings.Join(out, " · ")
}

// dayName is a slot's day (1 = Monday … 7 = Sunday), short.
func dayName(v web.View, day int) string {
	monday := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC) // a Monday
	return dash.Weekday(v, monday.AddDate(0, 0, day-1), true)
}

// offeringCodes names offerings in the change history: "CSC201 G2".
func offeringCodes(s m07.Snapshot, mv m07.MyView) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, o := range s.Offerings {
		out[o.ID] = o.CourseCode + " " + o.Group
	}
	for _, l := range mv.Lines {
		if l.Offering != nil {
			out[l.OfferingID] = l.Offering.CourseCode + " " + l.Offering.Group
		}
	}
	return out
}

// gateFrom is a blocked gate in the page's words, with what clears it.
func gateFrom(v web.View, g apperr.Gate, mv m07.MyView, status string) gateView {
	key := "web.student.registration.gate." + strings.ReplaceAll(g.Code, ".", "_")
	gv := gateView{Title: v.T(key), Body: v.T(key + "_body")}
	if gv.Body == key+"_body" {
		gv.Body = ""
	}
	if gv.Title == key {
		gv.Title, gv.Body = i18n.T(v.Locale, "gate."+g.Code), ""
	}
	if g.Code == string(gate.WindowClosed) {
		per := mv.Semester.Registration
		if status == string(m07.StatusRegistered) {
			per = mv.Semester.AddDrop
			gv.Title = v.T("web.student.registration.gate.add_drop_closed")
			gv.Body = ""
		}
		switch {
		case g.OpensAt != nil:
			gv.Body = strings.ReplaceAll(v.T("web.student.registration.gate.opens"), "{date}", dash.LongDate(v, *g.OpensAt))
		case per != nil:
			gv.Body = strings.ReplaceAll(v.T("web.student.registration.gate.closed_on"), "{date}", dash.LongDate(v, per.EndsOn))
		}
	}
	if g.Clear != nil {
		switch g.Clear.Type {
		case "pay_instalment":
			gv.Action, gv.Href = v.T("web.student.registration.gate.pay"), "/fees"
		case "request_late_registration":
			gv.Action, gv.Href = v.T("web.student.registration.gate.ask_late"), regPath+"/requests#late"
		case "see_hold": // a hold placed by an office (M17): /holds says what lifts it
			gv.Body, gv.Action, gv.Href = v.T("web.student.holds.gate_body"), v.T("web.student.holds.see"), "/holds"
		}
	}
	return gv
}

// attach puts an error next to the offering it is about, or above the list.
func attach(v web.View, p *regPage, offering string, err error) {
	if err == nil {
		return
	}
	msg, course := regError(v, err)
	// the add/drop diff first: its rows are what the review shows
	for i := range p.Adds {
		if course != "" && p.Adds[i].Code == course {
			p.Adds[i].Error = msg
			return
		}
	}
	for i := range p.Drops {
		if course != "" && p.Drops[i].Code == course {
			p.Drops[i].Error = msg
			return
		}
	}
	for i := range p.Electives {
		if p.Electives[i].ID == offering || (offering == "" && course != "" && p.Electives[i].Code == course && p.Electives[i].Add) {
			p.Electives[i].Error = msg
			return
		}
	}
	for i := range p.Lines {
		if p.Lines[i].OfferingID == offering || (offering == "" && course != "" && p.Lines[i].Code == course) {
			p.Lines[i].Error = msg
			return
		}
	}
	p.Error = msg
}

// errMessage is an error in the page's words, and the course it is about if any.
func regError(v web.View, err error) (string, string) {
	var e *apperr.Error
	if !errors.As(err, &e) {
		return v.T("web.student.registration.err.failed"), ""
	}
	param := func(k string) string {
		if x, ok := e.Params[k]; ok {
			return fmt.Sprint(x)
		}
		return ""
	}
	course := param("course")
	switch e.Code {
	case apperr.CodeGateBlocked:
		var parts []string
		for _, g := range e.Gates {
			key := "web.student.registration.gate." + strings.ReplaceAll(g.Code, ".", "_")
			if t := v.T(key); t != key {
				parts = append(parts, t)
			} else {
				parts = append(parts, i18n.T(v.Locale, "gate."+g.Code))
			}
		}
		return strings.Join(parts, " · "), ""
	case "registration.clash":
		day, _ := e.Params["day"].(int)
		return strings.NewReplacer("{course}", course, "{with}", param("with"), "{day}", dayName(v, day), "{start}", param("start")).
			Replace(v.T("web.student.registration.err.clash")), course
	case "registration.offering_full":
		return strings.NewReplacer("{course}", course, "{group}", param("group")).Replace(v.T("web.student.registration.err.full")), course
	case "registration.credits_out_of_range":
		return strings.NewReplacer("{total}", param("total"), "{min}", param("min"), "{max}", param("max")).
			Replace(v.T("web.student.registration.err.credits")), ""
	case "registration.line_locked":
		return strings.ReplaceAll(v.T("web.student.registration.err.locked"), "{course}", course), course
	case "registration.course_already_added":
		return strings.ReplaceAll(v.T("web.student.registration.err.already"), "{course}", course), course
	case "registration.offering_not_open":
		if course != "" {
			return strings.ReplaceAll(v.T("web.student.registration.err.not_open"), "{course}", course), course
		}
	case "registration.stale_version":
		return v.T("web.student.registration.err.stale"), ""
	}
	if t := i18n.T(v.Locale, string(e.Code)); t != string(e.Code) {
		return t, course
	}
	return v.T("web.student.registration.err.failed"), course
}

// regProblem: no student record or no semester to register for is a page of its own; other
// errors are a failure.
func (h *handlers) regProblem(w http.ResponseWriter, r *http.Request, v web.View, frame homePage, err error) {
	e := apperr.As(err)
	p := regPage{Frame: frame, Title: v.T("web.student.registration.title"), Crumb: v.T("web.student.shell.courses")}
	status := e.Status
	switch e.Code {
	case "registration.no_semester", "registration.not_a_student":
		p.Sub, status = i18n.T(v.Locale, string(e.Code)), http.StatusOK
	default:
		p.Error, _ = regError(v, err)
	}
	web.Render(w, r, status, v, registrationView(v, p))
}

// frame is the student's top bar, Courses on.
func (h *handlers) courseFrame(ctx context.Context, v web.View) (homePage, bool) {
	m, err := h.d.Me.Get(ctx)
	if err != nil || m.Student == nil {
		return homePage{}, false
	}
	name := strings.TrimSpace(m.GivenNames + " " + m.FamilyName)
	p := homePage{Name: name, Matricule: m.Student.Matricule, Initials: dash.Initials(name), Section: "courses"}
	if term := dash.CurrentTerm(ctx, h.d.Calendar, dash.Today(dash.Now(ctx, h.d.Clock))); term.Year != nil {
		p.Year = term.Year.Code
	}
	return p, true
}

// ---------- draft: add, switch, remove ----------

func formID(r *http.Request, name string) uuid.UUID {
	id, err := uuid.Parse(r.FormValue(name))
	if err != nil {
		return uuid.Nil
	}
	return id
}

func formVersion(r *http.Request) int {
	n, _ := strconv.Atoi(r.FormValue("version"))
	return n
}

func (h *handlers) addLine(w http.ResponseWriter, r *http.Request) {
	off := r.FormValue("offering")
	_, err := h.d.Registration.AddLine(r.Context(), formID(r, "registration"), formID(r, "offering"), formVersion(r))
	h.afterEdit(w, r, off, err)
}

func (h *handlers) removeLine(w http.ResponseWriter, r *http.Request) {
	off := r.FormValue("offering")
	_, err := h.d.Registration.RemoveLine(r.Context(), formID(r, "registration"), formID(r, "offering"), formVersion(r))
	h.afterEdit(w, r, off, err)
}

// afterEdit goes back to the draft, or shows it again with the error next to the course.
func (h *handlers) afterEdit(w http.ResponseWriter, r *http.Request, offering string, err error) {
	if err == nil {
		http.Redirect(w, r, regPath+"?saved=1", http.StatusSeeOther)
		return
	}
	h.renderMain(w, r, apperr.As(err).Status, "", offering, err)
}

// ---------- review and submit ----------

func (h *handlers) review(w http.ResponseWriter, r *http.Request) {
	h.renderReview(w, r, http.StatusOK, nil)
}

func (h *handlers) renderReview(w http.ResponseWriter, r *http.Request, status int, err error) {
	v := web.NewView(r, "web.student.registration.review.title")
	frame, ok := h.courseFrame(r.Context(), v)
	if !ok {
		web.NotFound(w, r)
		return
	}
	mv, merr := h.d.Registration.MyRegistration(r.Context())
	if merr != nil {
		h.regProblem(w, r, v, frame, merr)
		return
	}
	if mv.Registration == nil || mv.Registration.Status != m07.StatusDraft {
		http.Redirect(w, r, regPath, http.StatusSeeOther)
		return
	}
	p := h.page(r.Context(), v, frame, mv)
	p.Title, p.Sub, p.Key = v.T("web.student.registration.review.title"), v.T("web.student.registration.review.sub"), uuid.NewString()
	p.Electives = nil
	attach(v, &p, "", err)
	web.Render(w, r, status, v, reviewView(v, p))
}

func (h *handlers) submit(w http.ResponseWriter, r *http.Request) {
	_, err := h.d.Registration.Submit(r.Context(), formID(r, "registration"), formVersion(r), r.FormValue("key"))
	if err != nil {
		h.renderReview(w, r, apperr.As(err).Status, err)
		return
	}
	http.Redirect(w, r, regPath+"/done", http.StatusSeeOther)
}

// done is the success screen: registered, with the reference.
func (h *handlers) done(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.student.registration.done.title")
	frame, ok := h.courseFrame(r.Context(), v)
	if !ok {
		web.NotFound(w, r)
		return
	}
	mv, err := h.d.Registration.MyRegistration(r.Context())
	if err != nil {
		h.regProblem(w, r, v, frame, err)
		return
	}
	if mv.Registration == nil || mv.Registration.Status != m07.StatusRegistered {
		http.Redirect(w, r, regPath, http.StatusSeeOther)
		return
	}
	p := h.page(r.Context(), v, frame, mv)
	p.Title = v.T("web.student.registration.done.title")
	web.Render(w, r, http.StatusOK, v, doneView(v, p))
}

// ---------- add/drop ----------

// changeSet is the add/drop change set from a form or a query: offerings to add and to drop.
// Picking another group of a registered course drops the current group in the same change
// (the service needs both to switch).
func changeSet(vals url.Values, mv m07.MyView, snap m07.Snapshot) (add, drop []uuid.UUID) {
	parse := func(list []string) []uuid.UUID {
		var out []uuid.UUID
		for _, s := range list {
			if id, err := uuid.Parse(s); err == nil && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	add, drop = parse(vals["add"]), parse(vals["drop"])
	course := map[uuid.UUID]uuid.UUID{}
	for _, o := range snap.Offerings {
		course[o.ID] = o.CourseID
	}
	for _, a := range add {
		for _, l := range mv.Lines {
			if l.CourseID == course[a] && l.OfferingID != a && !slices.Contains(drop, l.OfferingID) {
				drop = append(drop, l.OfferingID)
			}
		}
	}
	return add, drop
}

func (h *handlers) change(w http.ResponseWriter, r *http.Request) {
	h.renderChange(w, r, http.StatusOK, false, nil)
}

func (h *handlers) changeReview(w http.ResponseWriter, r *http.Request) {
	h.renderChange(w, r, http.StatusOK, true, nil)
}

// renderChange is the add/drop screen (review false) or its diff review.
func (h *handlers) renderChange(w http.ResponseWriter, r *http.Request, status int, review bool, err error) {
	v := web.NewView(r, "web.student.registration.change.title")
	frame, ok := h.courseFrame(r.Context(), v)
	if !ok {
		web.NotFound(w, r)
		return
	}
	mv, merr := h.d.Registration.MyRegistration(r.Context())
	if merr != nil {
		h.regProblem(w, r, v, frame, merr)
		return
	}
	if mv.Registration == nil || mv.Registration.Status != m07.StatusRegistered {
		http.Redirect(w, r, regPath, http.StatusSeeOther)
		return
	}
	snap, _ := h.d.Registration.MySnapshot(r.Context())
	p := h.page(r.Context(), v, frame, mv)
	p.Title = v.T("web.student.registration.change.title")
	p.Sub = v.T("web.student.registration.change.sub")
	vals := r.URL.Query()
	if r.Method == http.MethodPost {
		vals = r.PostForm
	}
	add, drop := changeSet(vals, mv, snap)
	q := url.Values{}
	for _, id := range add {
		q.Add("add", id.String())
	}
	for _, id := range drop {
		q.Add("drop", id.String())
	}
	p.Query = q.Encode()
	p.After = p.Total
	for i := range p.Lines {
		if slices.Contains(drop, uuid.MustParse(p.Lines[i].OfferingID)) {
			p.Lines[i].Drop = true
			p.Drops = append(p.Drops, p.Lines[i])
			p.After -= p.Lines[i].Credits
		}
	}
	for i := range p.Electives {
		if slices.Contains(add, uuid.MustParse(p.Electives[i].ID)) {
			p.Electives[i].Add = true
			p.Adds = append(p.Adds, p.Electives[i])
			p.After += p.Electives[i].Credits
		}
	}
	if !review {
		attach(v, &p, "", err)
		web.Render(w, r, status, v, addDropView(v, p))
		return
	}
	if len(p.Adds) == 0 && len(p.Drops) == 0 {
		http.Redirect(w, r, regPath+"/change", http.StatusSeeOther)
		return
	}
	p.Title, p.Sub, p.Key = v.T("web.student.registration.change.review_title"), v.T("web.student.registration.change.review_sub"), uuid.NewString()
	attach(v, &p, "", err)
	web.Render(w, r, status, v, changeReviewView(v, p))
}

func (h *handlers) confirmChange(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	add, drop := formIDs(r.PostForm["add"]), formIDs(r.PostForm["drop"])
	_, err := h.d.Registration.AddDrop(r.Context(), formID(r, "registration"), formVersion(r),
		m07.AddDropInput{Add: add, Drop: drop}, r.FormValue("key"))
	if err != nil {
		h.renderChange(w, r, apperr.As(err).Status, true, err)
		return
	}
	http.Redirect(w, r, regPath+"?changed=1", http.StatusSeeOther)
}

// formIDs reads offering ids; one that isn't a UUID becomes the nil UUID, which the service
// refuses as not open.
func formIDs(list []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(list))
	for _, s := range list {
		id, err := uuid.Parse(s)
		if err != nil {
			id = uuid.Nil
		}
		out = append(out, id)
	}
	return out
}

// ---------- late registration and over-credit requests ----------

func (h *handlers) requests(w http.ResponseWriter, r *http.Request) {
	p := requestsPage{}
	if k := r.URL.Query().Get("sent"); k == "late" || k == "over_credit" {
		p.Notice = "web.student.registration.requests.sent_" + k
	}
	h.renderRequests(w, r, http.StatusOK, p)
}

func (h *handlers) renderRequests(w http.ResponseWriter, r *http.Request, status int, p requestsPage) {
	v := web.NewView(r, "web.student.registration.requests.title")
	frame, ok := h.courseFrame(r.Context(), v)
	if !ok {
		web.NotFound(w, r)
		return
	}
	p.Frame = frame
	if p.Notice != "" {
		p.Notice = v.T(p.Notice)
	}
	es, err := h.d.Registration.MyExceptions(r.Context())
	if err != nil && p.Error == "" {
		p.Error = i18n.T(v.Locale, string(apperr.As(err).Code))
	}
	for _, e := range es {
		rv := requestView{Kind: v.T("web.student.registration.requests.kind." + string(e.Kind)),
			Status: v.T("web.student.registration.requests.status." + string(e.Status)), Reason: e.Reason, Note: e.DecisionNote,
			Asked: strings.ReplaceAll(v.T("web.student.registration.requests.asked"), "{date}", dash.LongDate(v, e.RequestedAt))}
		switch e.Status {
		case m07.ExceptionApproved:
			rv.Tone = "success"
		case m07.ExceptionRefused:
			rv.Tone = "danger"
		default:
			rv.Tone = "warning"
		}
		if e.Credits != nil {
			rv.Detail = strings.ReplaceAll(v.T("web.student.registration.requests.credits_detail"), "{n}", strconv.Itoa(*e.Credits))
		}
		if e.UntilOn != nil {
			rv.Detail = strings.ReplaceAll(v.T("web.student.registration.late_until"), "{date}", dash.ShortDate(v, *e.UntilOn))
		}
		p.Items = append(p.Items, rv)
	}
	l := listOf(r, regPath+"/requests", "")
	all := p.Items
	p.Items = web.Slice(&l.Table, all)
	if l.pages(len(all)) {
		pg := l.pager(v, len(all), len(p.Items))
		p.Pager = &pg
	}
	web.Render(w, r, status, v, requestsView(v, p))
}

func (h *handlers) ask(w http.ResponseWriter, r *http.Request) {
	kind, reason, credits := r.FormValue("kind"), r.FormValue("reason"), strings.TrimSpace(r.FormValue("credits"))
	var err error
	if kind == string(m07.ExceptionOverCredit) {
		n, cerr := strconv.Atoi(credits)
		if cerr != nil {
			err = apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "credits", "rule": "1 to 60"})
		} else {
			_, err = h.d.Registration.RequestOverCredit(r.Context(), n, reason)
		}
	} else {
		kind = string(m07.ExceptionLate)
		_, err = h.d.Registration.RequestLate(r.Context(), reason)
	}
	if err == nil {
		http.Redirect(w, r, regPath+"/requests?sent="+kind, http.StatusSeeOther)
		return
	}
	v := web.NewView(r, "web.student.registration.requests.title")
	e := apperr.As(err)
	p := requestsPage{Kind: kind, Reason: reason, Credits: credits}
	p.ErrField, _ = e.Params["field"].(string)
	switch p.ErrField {
	case "reason", "credits":
		p.Error = v.T("web.student.registration.requests.invalid_" + p.ErrField)
	default:
		p.ErrField = ""
		p.Error, _ = regError(v, err)
	}
	h.renderRequests(w, r, e.Status, p)
}

// replaceN fills {n}.
func replaceN(s string, n int) string { return strings.ReplaceAll(s, "{n}", strconv.Itoa(n)) }

// replacePairs fills {placeholders}: pairs of old, new.
func replacePairs(s string, pairs ...string) string { return strings.NewReplacer(pairs...).Replace(s) }
