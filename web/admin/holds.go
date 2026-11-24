package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/hold"
	"unisys/internal/lifecycle/student"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/web"
	c "unisys/web/components"
)

// Students → Records → Holds (M17, LLD § 10.2; Paper P3-14 "Place hold drawer", P3-00 Students
// shell): the holds list (tabs Active · Lifted · All, filters, search, pager, bulk lift), the
// place and lift drawers, and the Holds panel on a student's record. Every right is the hold
// service's: PlaceOptions offers only the kinds the caller's role places, LiftOptions says whether
// the caller may lift a hold and, when not, why and who can.

const holdsPath = "/admin/students/holds"

// ---------- the list ----------

type holdsPage struct {
	Rows      []hold.View
	Table     web.Table
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Bulk      *c.BulkProps
	Report    *c.BulkReportProps
	Notice    string
	Tab       string // "", "lifted" or "all"
	CanPlace  bool
	Records   bool // the caller opens student records: a row's student links to the record
	Place     *placeForm
	Lift      *liftForm
}

func (h *handlers) holdsList(w http.ResponseWriter, r *http.Request) {
	h.renderHolds(w, r, http.StatusOK)
}

func (h *handlers) renderHolds(w http.ResponseWriter, r *http.Request, status int) {
	ctx := r.Context()
	v := web.NewView(r, "web.holds.title")
	if h.d.Holds == nil || !h.d.Holds.CanRead(ctx) {
		noAccess(w, r)
		return
	}
	q := r.URL.Query()
	t := listTable(r, holdsPath, "lift", "place", "held")
	p := holdsPage{Table: t, Records: h.d.Students != nil && h.d.Students.CanReadRecords(ctx), CanPlace: h.d.Holds.CanPlace(ctx),
		Notice: holdNotice(v, q.Get("held")), Report: web.BulkReportOf(r)}
	f := hold.Filter{Q: t.Get("q")}
	active, lifted := hold.StatusActive, hold.StatusLifted
	switch p.Tab = t.Get("status"); p.Tab {
	case "lifted":
		f.Status = &lifted
	case "all":
	default:
		p.Tab, f.Status = "", &active
	}
	if k := hold.Kind(t.Get("kind")); k.Valid() {
		f.Kind = &k
	}
	if b := hold.Block(t.Get("block")); b.Valid() {
		f.Block = &b
	}
	switch t.Get("by") {
	case hold.OriginSystem:
		yes := true
		f.BySystem = &yes
	case hold.OriginStaff:
		no := false
		f.BySystem = &no
	}
	f.FacultyID, f.ProgrammeID, f.StudentID = idParam(t, "faculty"), idParam(t, "programme"), idParam(t, "student")
	page, err := h.d.Holds.List(ctx, f, t.Offset(), t.Size)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if t.Offset() >= page.Total && page.Total > 0 { // past the last page: show the last
		fitPage(&t, page.Total)
		if page, err = h.d.Holds.List(ctx, f, t.Offset(), t.Size); err != nil {
			h.problem(w, r, err)
			return
		}
	}
	p.Table, p.Rows = t, page.Items
	n := page.Counts
	p.Tabs = []c.Tab{
		{Label: v.T("web.holds.tab.active"), Href: t.Href("status", ""), Count: web.Number(v, n.Active), Tone: c.Danger, Active: p.Tab == ""},
		{Label: v.T("web.holds.tab.lifted"), Href: t.Href("status", "lifted"), Count: web.Number(v, n.Lifted), Active: p.Tab == "lifted"},
		{Label: v.T("web.holds.tab.all"), Href: t.Href("status", "all"), Count: web.Number(v, n.Active+n.Lifted), Active: p.Tab == "all"},
	}
	if n.Active == 0 {
		p.Tabs[0].Tone = ""
	}
	p.Search = c.SearchProps{Action: t.Path, Value: f.Q, Placeholder: v.T("web.admin.students.search"), Hidden: t.Keep("q")}
	kinds := web.Filter{Key: "kind", Label: v.T("web.holds.col.kind")}
	for _, k := range hold.Kinds {
		kinds.Options = append(kinds.Options, web.FilterValue{Value: string(k), Label: v.T("hold.kind." + string(k)), Count: n.Kinds[k]})
	}
	blocks := web.Filter{Key: "block", Label: v.T("web.holds.col.blocks")}
	for _, b := range hold.Blocks {
		blocks.Options = append(blocks.Options, web.FilterValue{Value: string(b), Label: v.T("hold.block." + string(b))})
	}
	by := web.Filter{Key: "by", Label: v.T("web.holds.filter.by"), Options: []web.FilterValue{
		{Value: hold.OriginSystem, Label: v.T("web.holds.by.system"), Count: n.System},
		{Value: hold.OriginStaff, Label: v.T("web.holds.by.staff"), Count: n.Staff}}}
	faculties := web.Filter{Key: "faculty", Label: v.T("web.admin.students.filter.faculty")}
	for id, name := range h.facultyNames(ctx, v) {
		faculties.Options = append(faculties.Options, web.FilterValue{Value: id.String(), Label: name})
	}
	programmes := web.Filter{Key: "programme", Label: v.T("web.admin.window.col.programme")}
	for id, code := range h.programmeCodes(ctx) {
		programmes.Options = append(programmes.Options, web.FilterValue{Value: id.String(), Label: code})
	}
	sortOptions(&faculties)
	sortOptions(&programmes)
	fs := []web.Filter{kinds, blocks, by, faculties, programmes}
	if f.StudentID != nil { // only as a chip: the student filter comes from a link (the Holds column)
		label := f.StudentID.String()[:8]
		for _, x := range p.Rows {
			if x.Student != nil {
				label = x.Student.Matricule + " · " + x.Student.Name
				break
			}
		}
		fs = append(fs, web.Filter{Key: "student", Label: v.T("web.admin.window.col.student"),
			Options: []web.FilterValue{{Value: f.StudentID.String(), Label: label}}})
	}
	p.FilterBar = t.Filters(v, v.T(plural(page.Total, "web.holds.match_one", "web.holds.match")), page.Total, fs...)
	p.Pager = t.Pager(v, page.Total, len(p.Rows))
	if p.CanPlace && slices.ContainsFunc(p.Rows, func(x hold.View) bool { return x.Active() }) {
		p.Bulk = &c.BulkProps{Form: "holds-bulk", Action: holdsPath + "/bulk", Hidden: t.Bulk(v), Selected: v.T("web.table.selected"),
			ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{{Label: v.T("web.holds.lift"), Value: "lift",
				Confirm: v.T("web.holds.bulk.lift_body"), Reason: v.T("web.table.reason"), Submit: v.T("web.holds.bulk.lift_submit")}}}
	}
	close := here(t)
	p.Place, p.Lift = h.holdDrawers(r, v, q, close, nil)
	web.Render(w, r, status, v, holdsView(v, h.studentsShell(r, v, "holds"), p))
}

// holdNotice is the line after placing or lifting a hold (?held=placed|lifted).
func holdNotice(v web.View, done string) string {
	if done != "placed" && done != "lifted" {
		return ""
	}
	return v.T("web.holds.done." + done)
}

// ---------- the record's panel ----------

// holdPanel is the Holds card on a student's record (P3-14 · Student record).
type holdPanel struct {
	Active   []hold.View
	Lifted   []hold.View
	CanLift  map[uuid.UUID]bool
	CanPlace bool
	Base     string // the record's address
	Notice   string
	Place    *placeForm
	Lift     *liftForm
}

// holdsPanel is the record's Holds card, or nil when the caller doesn't read holds.
func (h *handlers) holdsPanel(r *http.Request, v web.View, p student.Profile) *holdPanel {
	ctx := r.Context()
	if h.d.Holds == nil || !h.d.Holds.CanRead(ctx) {
		return nil
	}
	id := p.Student.ID
	hs, err := h.d.Holds.ForStudent(ctx, id)
	if err != nil {
		return nil
	}
	out := &holdPanel{CanLift: map[uuid.UUID]bool{}, CanPlace: h.d.Holds.CanPlace(ctx), Base: "/admin/students/" + id.String(),
		Notice: holdNotice(v, r.URL.Query().Get("held"))}
	for _, x := range hs {
		if !x.Active() {
			out.Lifted = append(out.Lifted, x)
			continue
		}
		out.Active = append(out.Active, x)
		if o, err := h.d.Holds.LiftOptions(ctx, x.ID); err == nil {
			out.CanLift[x.ID] = o.CanLift
		}
	}
	fixed := &pickedStudent{ID: id.String(), Name: studentName(&p), Matricule: p.Student.Matricule}
	out.Place, out.Lift = h.holdDrawers(r, v, r.URL.Query(), out.Base, fixed)
	return out
}

// ---------- the drawers ----------

// placeForm is the Place hold drawer (Paper 26KN-0). From a record the student is fixed; from the
// list the drawer finds one (the search posts the form back with do=search, keeping what's typed).
type placeForm struct {
	Fixed    *pickedStudent
	Picked   *pickedStudent
	Q        string
	Found    []pickedStudent
	Searched bool
	Kind     string
	Reason   string // a reason code; "other" takes Text
	Text     string
	Note     string
	Until    string
	Blocks   []string
	Opts     hold.PlaceOptions
	Errs     map[string]string
	Alert    string
	Back     string // where the drawer was opened: the list (with its filters) or the record
	Close    string
}

type pickedStudent struct{ ID, Name, Matricule string }

// Reasons are the reasons offered for the chosen kind.
func (f *placeForm) Reasons() []hold.Option {
	for _, k := range f.Opts.Kinds {
		if string(k.Kind) == f.Kind {
			return k.Reasons
		}
	}
	return nil
}

// Student is the student the hold goes on, if known.
func (f *placeForm) Student() *pickedStudent {
	if f.Fixed != nil {
		return f.Fixed
	}
	return f.Picked
}

// liftForm is the Lift hold drawer.
type liftForm struct {
	Opts   hold.LiftOptions
	Reason string
	Text   string
	Errs   map[string]string
	Alert  string
	Back   string
	Close  string
}

// holdForms carries a drawer that came back with mistakes from its post to the page it was
// opened on (the list or the record), which renders it again.
type holdForms struct {
	Place *placeForm
	Lift  *liftForm
}

type holdFormsKey struct{}

// holdDrawers is the drawer the page shows: one carried back from a post, else the one its
// address opens (?place=1, ?lift=<id>). fixed is the record's student.
func (h *handlers) holdDrawers(r *http.Request, v web.View, q url.Values, close string, fixed *pickedStudent) (*placeForm, *liftForm) {
	ctx := r.Context()
	if fs, ok := ctx.Value(holdFormsKey{}).(*holdForms); ok {
		if fs.Place != nil {
			fs.Place.Close, fs.Place.Back = close, close
		}
		if fs.Lift != nil {
			fs.Lift.Close, fs.Lift.Back = close, close
		}
		return fs.Place, fs.Lift
	}
	if q.Get("place") == "1" {
		opts, err := h.d.Holds.PlaceOptions(ctx)
		if err != nil || len(opts.Kinds) == 0 {
			return nil, nil
		}
		f := &placeForm{Fixed: fixed, Opts: opts, Kind: string(opts.Kinds[0].Kind), Blocks: []string{string(hold.BlockRegistration)},
			Errs: map[string]string{}, Back: close, Close: close}
		return f, nil
	}
	if id, err := uuid.Parse(q.Get("lift")); err == nil {
		opts, err := h.d.Holds.LiftOptions(ctx, id)
		if err != nil || (fixed != nil && opts.Hold.StudentID.String() != fixed.ID) {
			return nil, nil
		}
		return nil, &liftForm{Opts: opts, Errs: map[string]string{}, Back: close, Close: close}
	}
	return nil, nil
}

var recordPath = regexp.MustCompile(`^/admin/students/[0-9a-f-]{36}$`)

// holdBack is where a drawer's post answers: the list (with its query) or a record; else the list.
func holdBack(r *http.Request) *url.URL {
	if u, err := url.Parse(r.PostFormValue("back")); err == nil && u.Host == "" && u.Scheme == "" &&
		(u.Path == holdsPath || recordPath.MatchString(u.Path)) {
		return u
	}
	return &url.URL{Path: holdsPath}
}

// reshow renders the page a drawer was opened on again, with the drawer as posted.
func (h *handlers) reshow(w http.ResponseWriter, r *http.Request, back *url.URL, forms holdForms, status int) {
	q := back.Query()
	q.Del("held")
	back.RawQuery = q.Encode()
	w.Header().Set("HX-Replace-Url", back.RequestURI())
	out := r.Clone(context.WithValue(r.Context(), holdFormsKey{}, &forms))
	out.Method, out.URL, out.RequestURI = http.MethodGet, back, back.RequestURI()
	out.Form, out.PostForm = nil, nil
	if back.Path == holdsPath {
		h.renderHolds(w, out, status)
		return
	}
	out.SetPathValue("id", strings.TrimPrefix(back.Path, "/admin/students/"))
	h.renderRecord(w, out, status, nil)
}

// done goes back where the drawer was opened, saying what happened.
func holdDone(w http.ResponseWriter, r *http.Request, back *url.URL, what string) {
	q := back.Query()
	q.Del("place")
	q.Del("lift")
	q.Set("held", what)
	back.RawQuery = q.Encode()
	redirect(w, r, back.RequestURI())
}

// placeHold is the Place hold drawer's post: do=search finds a student, do=kind refreshes the
// reasons for the kind chosen (htmx, or the no-script button), anything else places the hold.
func (h *handlers) placeHold(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.holds.title")
	if h.d.Holds == nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	back := holdBack(r)
	opts, err := h.d.Holds.PlaceOptions(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if len(opts.Kinds) == 0 {
		noAccess(w, r)
		return
	}
	pf := r.PostFormValue
	f := &placeForm{Opts: opts, Q: strings.TrimSpace(pf("q")), Kind: pf("kind"), Reason: pf("reason"), Text: strings.TrimSpace(pf("reasonText")),
		Note: pf("note"), Until: pf("until"), Blocks: r.PostForm["blocks"], Errs: map[string]string{}}
	if !slices.ContainsFunc(opts.Kinds, func(k hold.KindOption) bool { return string(k.Kind) == f.Kind }) {
		if f.Kind != "" && pf("do") != "search" && pf("do") != "kind" { // a kind the caller's role doesn't place
			f.Errs["kind"] = message(v.Locale, hold.ErrNotPlacer)
		}
		f.Kind = string(opts.Kinds[0].Kind)
	}
	if back.Path != holdsPath { // from a record: the student is the record's
		f.Fixed = h.pickStudent(ctx, strings.TrimPrefix(back.Path, "/admin/students/"))
		if f.Fixed == nil {
			http.NotFound(w, r)
			return
		}
	} else if pf("do") != "search" {
		f.Picked = h.pickStudent(ctx, pf("student"))
	}
	switch pf("do") {
	case "search":
		f.Searched, f.Found = true, h.findStudents(ctx, f.Q)
		h.reshow(w, r, back, holdForms{Place: f}, http.StatusOK)
		return
	case "kind":
		h.reshow(w, r, back, holdForms{Place: f}, http.StatusOK)
		return
	}
	st := f.Student()
	if st == nil {
		f.Errs["student"] = v.T("web.holds.place.pick_student")
	}
	reason := f.Reason
	switch {
	case reason == "other" || reason == "":
		reason = f.Text
		if reason == "" {
			f.Errs["reason"] = v.T("web.holds.place.reason_required")
		}
	case !slices.ContainsFunc(f.Reasons(), func(o hold.Option) bool { return o.Code == reason }):
		f.Errs["reason"] = v.T("web.holds.place.reason_for_kind")
	}
	var blocks []hold.Block
	for _, b := range f.Blocks {
		blocks = append(blocks, hold.Block(b))
	}
	if len(blocks) == 0 {
		f.Errs["blocks"] = v.T("hold.bad_blocks")
	}
	var until *time.Time
	if f.Until != "" {
		d, err := time.Parse(time.DateOnly, f.Until)
		if err != nil {
			f.Errs["until"] = v.T("web.holds.place.bad_date")
		} else {
			until = &d
		}
	}
	if len(f.Errs) > 0 {
		h.reshow(w, r, back, holdForms{Place: f}, http.StatusUnprocessableEntity)
		return
	}
	sid, _ := uuid.Parse(st.ID)
	_, err = h.d.Holds.Place(ctx, hold.Manual{StudentID: sid, Kind: hold.Kind(f.Kind), Blocks: blocks, Reason: reason,
		Note: f.Note, Until: until})
	if err != nil {
		field := map[string]string{"hold.reason_required": "reason", "hold.bad_blocks": "blocks", "hold.until_past": "until",
			"hold.bad_kind": "kind", "hold.not_placer": "kind", "hold.unknown_student": "student"}[errCode(err)]
		if field == "" {
			var e *apperr.Error
			if errors.As(err, &e) && e.Status >= 500 {
				h.problem(w, r, err)
				return
			}
			f.Alert = message(v.Locale, err)
		} else {
			f.Errs[field] = message(v.Locale, err)
		}
		h.reshow(w, r, back, holdForms{Place: f}, http.StatusUnprocessableEntity)
		return
	}
	holdDone(w, r, back, "placed")
}

// pickStudent is the student a hold is placed on, by id; nil when unknown or the caller places no
// holds. It reads through the hold service, so the Bursar (fee holds, no student records) can too.
func (h *handlers) pickStudent(ctx context.Context, id string) *pickedStudent {
	sid, err := uuid.Parse(id)
	if err != nil || h.d.Holds == nil {
		return nil
	}
	row, err := h.d.Holds.PlaceTarget(ctx, sid)
	if err != nil {
		return nil
	}
	return &pickedStudent{ID: sid.String(), Name: row.Name, Matricule: row.Matricule}
}

// findStudents is the drawer's search: a matricule prefix or part of a name, for anyone who places
// holds (hold.Service.FindStudents).
func (h *handlers) findStudents(ctx context.Context, q string) []pickedStudent {
	if q == "" || h.d.Holds == nil {
		return nil
	}
	rows, err := h.d.Holds.FindStudents(ctx, q, 8)
	if err != nil {
		return nil
	}
	out := make([]pickedStudent, 0, len(rows))
	for _, s := range rows {
		out = append(out, pickedStudent{ID: s.ID.String(), Name: s.Name, Matricule: s.Matricule})
	}
	return out
}

// liftHold is the Lift drawer's post: a reason from the list offered, or the lifter's words.
func (h *handlers) liftHold(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.holds.title")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Holds == nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	back := holdBack(r)
	opts, err := h.d.Holds.LiftOptions(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	f := &liftForm{Opts: opts, Reason: r.PostFormValue("reason"), Text: strings.TrimSpace(r.PostFormValue("reasonText")), Errs: map[string]string{}}
	if !opts.CanLift {
		h.reshow(w, r, back, holdForms{Lift: f}, http.StatusForbidden)
		return
	}
	reason := f.Reason
	switch {
	case reason == "other" || reason == "":
		if reason = f.Text; reason == "" {
			f.Errs["reason"] = v.T("web.holds.lift.reason_required")
		}
	case !slices.ContainsFunc(opts.Reasons, func(o hold.Option) bool { return o.Code == reason }):
		f.Errs["reason"] = v.T("web.holds.lift.reason_required")
	}
	if len(f.Errs) > 0 {
		h.reshow(w, r, back, holdForms{Lift: f}, http.StatusUnprocessableEntity)
		return
	}
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	if _, err := h.d.Holds.Lift(ctx, id, version, reason); err != nil {
		var e *apperr.Error
		if errors.As(err, &e) && e.Status >= 500 {
			h.problem(w, r, err)
			return
		}
		if errCode(err) == "hold.reason_required" {
			f.Errs["reason"] = message(v.Locale, err)
		} else {
			f.Alert = bulkWhy(v, err)
		}
		if o, err := h.d.Holds.LiftOptions(ctx, id); err == nil {
			f.Opts = o
		}
		h.reshow(w, r, back, holdForms{Lift: f}, http.StatusUnprocessableEntity)
		return
	}
	holdDone(w, r, back, "lifted")
}

// bulkHolds lifts the holds ticked on the list with one reason (LiftMany): each hold is its own
// transaction, so one the caller may not lift is reported by student and the rest go ahead.
func (h *handlers) bulkHolds(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.holds.title")
	b := web.BulkOf(r, holdsPath)
	if h.d.Holds == nil || b.Do != "lift" || len(b.Items) == 0 {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	ids := make([]uuid.UUID, 0, len(b.Items))
	for _, it := range b.Items {
		ids = append(ids, it.ID)
	}
	name := func(id uuid.UUID) string {
		if x, err := h.d.Holds.Get(ctx, id); err == nil && x.Student != nil {
			return x.Student.Matricule + " · " + x.Student.Name + " · " + x.KindLabel
		}
		return id.String()
	}
	var run web.BulkRun
	if b.Reason == "" {
		for _, id := range ids {
			run.Add(name(id), v.T("web.holds.lift.reason_required"))
		}
		h.renderHolds(w, web.Replay(w, r, b, run.Report(v, "", v.T(plural(len(run.Failed), "web.holds.bulk.failed_one", "web.holds.bulk.failed")))), http.StatusOK)
		return
	}
	switch res, err := h.d.Holds.LiftMany(ctx, ids, b.Reason); {
	case err != nil:
		var e *apperr.Error
		if !errors.As(err, &e) || e.Status >= 500 {
			h.problem(w, r, err)
			return
		}
		run.OK = len(res.Lifted)
		for _, id := range ids {
			if !slices.Contains(res.Lifted, id) {
				run.Add(name(id), message(v.Locale, err))
			}
		}
	default:
		run.OK = len(res.Lifted)
		for _, x := range res.Refused {
			run.Add(name(x.ID), i18n.T(v.Locale, x.Code))
		}
	}
	report := run.Report(v, v.T(plural(run.OK, "web.holds.bulk.lifted_one", "web.holds.bulk.lifted")),
		v.T(plural(len(run.Failed), "web.holds.bulk.failed_one", "web.holds.bulk.failed")))
	h.renderHolds(w, web.Replay(w, r, b, report), http.StatusOK)
}

// ---------- shared ----------

// holdsNav is the Students panel's Holds entry: the list and how many are in force, for hold
// readers; greyed for the rest.
func (h *handlers) holdsNav(ctx context.Context) (href, count string) {
	if h.d.Holds == nil || !h.d.Holds.CanRead(ctx) {
		return "", ""
	}
	active := hold.StatusActive
	page, err := h.d.Holds.List(ctx, hold.Filter{Status: &active}, 0, 1)
	if err != nil {
		return holdsPath, ""
	}
	return holdsPath, strconv.Itoa(page.Counts.Active)
}

// holdCountsFor is each listed student's holds in force, for the All students list's Holds
// column; nil when the caller doesn't read holds (the column is left out).
func (h *handlers) holdCountsFor(ctx context.Context, rows []student.Listed) map[uuid.UUID]int {
	if h.d.Holds == nil || h.d.HoldCounts == nil || !h.d.Holds.CanRead(ctx) {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, s := range rows {
		ids = append(ids, s.ID)
	}
	out, err := h.d.HoldCounts.ActiveCounts(ctx, ids)
	if err != nil {
		return nil
	}
	return out
}

// holdTone is a kind's tag colour (Paper: Fees rose, Academic lilac).
func holdTone(k hold.Kind) string {
	return map[hold.Kind]string{hold.KindFee: "rose", hold.KindDocuments: "lilac", hold.KindDiscipline: "sun",
		hold.KindLibrary: "teal", hold.KindOther: "stone"}[k]
}

// roleNames are roles in words: "Bursar, Registrar".
func roleNames(v web.View, roles []string) string {
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		out = append(out, v.T("role.name."+r))
	}
	return strings.Join(out, ", ")
}

// placedBy is "System" or the person, with the day.
func placedBy(v web.View, x hold.View) string {
	who := x.PlacedByName
	if x.System() || who == "" {
		who = v.T("web.holds.by.system")
	}
	return who + " · " + shortDate(v, x.PlacedAt)
}

// liftedBy is who lifted it ("System" for the system), the day and the reason.
func liftedBy(v web.View, x hold.View) string {
	if x.LiftedAt == nil {
		return ""
	}
	who := x.LiftedByName
	if x.LiftedBy == nil || who == "" {
		who = v.T("web.holds.by.system")
	}
	return join(" · ", who, shortDate(v, *x.LiftedAt), x.LiftReasonLabel)
}

// studentHref is where a row's student goes: the record when the caller reads records, else the
// list filtered to that student.
func studentHref(records bool, id uuid.UUID) string {
	if records {
		return "/admin/students/" + id.String()
	}
	return holdsPath + "?status=all&student=" + id.String()
}

// whyNot is why the caller can't lift a hold, in words.
func whyNot(v web.View, code string) string {
	return i18n.T(v.Locale, code)
}
