package admin

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Results (M13, A-19, Paper P5-19): where a semester's marks are, an offering's
// marks sheet (its lecturers enter marks in a grid, set CA items and submit; the HOD and the
// Dean approve or return it), all through the marks service.

// Marks is what the pages need of the marks module (marks.Service).
type Marks interface {
	Open(ctx context.Context, offering uuid.UUID) (marks.View, error)
	Get(ctx context.Context, id uuid.UUID) (marks.View, error)
	SetItems(ctx context.Context, id uuid.UUID, version int, items []marks.Item) (marks.View, error)
	Enter(ctx context.Context, id uuid.UUID, entries []marks.Entry) (marks.View, error)
	Submit(ctx context.Context, id uuid.UUID, version int) (marks.View, error)
	Approve(ctx context.Context, id uuid.UUID, version int, comment string) (marks.View, error)
	Return(ctx context.Context, id uuid.UUID, version int, comment string) (marks.View, error)
	Progress(ctx context.Context, f marks.ProgressFilter) ([]marks.Progress, error)
}

// ---------- the board (P5-19 department results tracker) ----------

type marksBoard struct {
	Sem        semesterPick
	Mine       bool
	Status     string
	Rows       []marks.Progress
	Counts     map[string]int
	Total      int
	Flash      string
	ScopeTabs  []c.Tab
	StatusTabs []c.Tab
	SemTabs    []c.Tab
	ViewTabs   []c.Tab // marks sheets | juries (when results are built)
}

var marksStatuses = []string{"not_started", "draft", "at_hod", "at_dean", "approved"}

func (h *handlers) marksBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.marks.title")
	q := r.URL.Query()
	p := marksBoard{Sem: h.semesters(ctx, q.Get("semester")), Mine: q.Get("scope") == "mine", Status: q.Get("status"), Counts: map[string]int{}}
	if !slices.Contains(marksStatuses, p.Status) {
		p.Status = ""
	}
	switch q.Get("done") {
	case "not_started":
		p.Flash = v.T("web.marks.flash.not_started")
	}
	if p.Sem.Sel != nil && h.d.Marks != nil {
		all, err := h.d.Marks.Progress(ctx, marks.ProgressFilter{Semester: p.Sem.Sel.ID, Mine: p.Mine})
		if err != nil {
			h.problem(w, r, err)
			return
		}
		p.Total = len(all)
		for _, row := range all {
			p.Counts[row.Status]++
			if p.Status == "" || row.Status == p.Status {
				p.Rows = append(p.Rows, row)
			}
		}
	}
	href := func(scope, status, sem string) string {
		vals := url.Values{}
		if scope != "" {
			vals.Set("scope", scope)
		}
		if status != "" {
			vals.Set("status", status)
		}
		if sem != "" {
			vals.Set("semester", sem)
		}
		if len(vals) == 0 {
			return "/admin/marks"
		}
		return "/admin/marks?" + vals.Encode()
	}
	scope := ""
	if p.Mine {
		scope = "mine"
	}
	p.ScopeTabs = []c.Tab{
		{Label: v.T("web.marks.scope.unit"), Href: href("", "", p.Sem.ID()), Active: !p.Mine},
		{Label: v.T("web.marks.scope.mine"), Href: href("mine", "", p.Sem.ID()), Active: p.Mine},
	}
	p.StatusTabs = []c.Tab{{Label: v.T("web.marks.all"), Href: href(scope, "", p.Sem.ID()), Count: strconv.Itoa(p.Total), Active: p.Status == ""}}
	for _, st := range marksStatuses {
		p.StatusTabs = append(p.StatusTabs, c.Tab{Label: v.T("web.marks.status." + st), Href: href(scope, st, p.Sem.ID()),
			Count: strconv.Itoa(p.Counts[st]), Active: p.Status == st})
	}
	for _, s := range p.Sem.List {
		name := s.NameEN
		if v.Locale == "fr" {
			name = s.NameFR
		}
		p.SemTabs = append(p.SemTabs, c.Tab{Label: name, Href: href(scope, p.Status, s.ID.String()), Active: p.Sem.Sel != nil && p.Sem.Sel.ID == s.ID})
	}
	if h.d.Results != nil {
		p.ViewTabs = h.resultsTabs(v, "sheets", p.Sem.ID())
	}
	web.Render(w, r, http.StatusOK, v, marksBoardView(v, h.academicsShell(r, v, "results"), p))
}

// marksOpen opens an offering's sheet (its lecturers create it the first time) and goes to it.
func (h *handlers) marksOpen(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Marks == nil {
		web.NotFound(w, r)
		return
	}
	s, err := h.d.Marks.Open(r.Context(), id)
	if err != nil {
		if errCode(err) == "marks.not_found" {
			redirect(w, r, "/admin/marks?done=not_started")
			return
		}
		h.problem(w, r, err)
		return
	}
	redirect(w, r, "/admin/marks/"+s.ID.String())
}

// ---------- one sheet (P5-19 lecturer sheet, submit, HOD review, routed, read-only) ----------

type marksPage struct {
	S      marks.View
	Form   marksForm
	Items  *itemsForm
	Submit bool
	Return *returnForm
	Flash  string
	Alert  string
}

// marksForm is the grid as typed: a value per student and item ("" = blank), with errors.
type marksForm struct {
	Values map[string]string
	Errs   map[string]string
}

type itemsForm struct {
	Rows []itemRow
	Errs map[string]string
}

type itemRow struct{ Code, Name, Max string }

type returnForm struct {
	Comment, Err string
}

// cellName is a grid input's name: "m.<student>.<item>", the exam as "_exam".
func cellName(student uuid.UUID, item string) string {
	if item == marks.Exam {
		item = "_exam"
	}
	return "m." + student.String() + "." + item
}

func (h *handlers) marksSheet(w http.ResponseWriter, r *http.Request) {
	h.renderSheet(w, r, http.StatusOK, nil, nil, nil, "")
}

func (h *handlers) sheetID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Marks == nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) renderSheet(w http.ResponseWriter, r *http.Request, status int, form *marksForm, items *itemsForm, ret *returnForm, alert string) {
	id, ok := h.sheetID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.marks.title")
	s, err := h.d.Marks.Get(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p := marksPage{S: s, Alert: alert}
	if form != nil {
		p.Form = *form
	} else {
		p.Form = formFromSheet(s)
	}
	q := r.URL.Query()
	if s.Rights.Enter && (q.Get("items") == "1" || items != nil) {
		if items != nil {
			p.Items = items
		} else {
			p.Items = itemsFromSheet(s)
		}
	}
	p.Submit = s.Rights.Submit && q.Get("submit") == "1"
	if s.Rights.Return && (q.Get("return") == "1" || ret != nil) {
		p.Return = &returnForm{}
		if ret != nil {
			p.Return = ret
		}
	}
	switch q.Get("done") {
	case "saved":
		p.Flash = v.T("web.marks.flash.saved")
	case "items":
		p.Flash = v.T("web.marks.flash.items")
	case "submitted":
		p.Flash = v.T("web.marks.flash.submitted")
	case "approved":
		p.Flash = v.T("web.marks.flash.approved")
	case "returned":
		p.Flash = v.T("web.marks.flash.returned")
	}
	web.Render(w, r, status, v, marksSheetView(v, h.academicsShell(r, v, "results"), p))
}

// formFromSheet is the grid as stored.
func formFromSheet(s marks.View) marksForm {
	f := marksForm{Values: map[string]string{}, Errs: map[string]string{}}
	for _, c := range s.Cells {
		f.Values[cellName(c.StudentID, c.Item)] = cellText(c)
	}
	return f
}

func cellText(c marks.Cell) string {
	if c.Flag != "" {
		return string(c.Flag)
	}
	if c.Score != nil {
		return c.Score.String()
	}
	return ""
}

func itemsFromSheet(s marks.View) *itemsForm {
	f := &itemsForm{Errs: map[string]string{}}
	for _, it := range s.Items {
		f.Rows = append(f.Rows, itemRow{Code: it.Code, Name: it.Name, Max: it.Max.String()})
	}
	for len(f.Rows) < len(s.Items)+2 && len(f.Rows) < marks.MaxItems {
		f.Rows = append(f.Rows, itemRow{})
	}
	return f
}

// saveMarks saves the grid: the cells that changed. Each is read here first (a number with one
// decimal at most and within its maximum, ABS or EXC, or blank), so a mistake comes back marked
// and nothing is saved.
func (h *handlers) saveMarks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := h.sheetID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.marks.title")
	s, err := h.d.Marks.Get(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	stored := formFromSheet(s)
	f := marksForm{Values: map[string]string{}, Errs: map[string]string{}}
	var entries []marks.Entry
	columns := []string{}
	for _, it := range s.Items {
		columns = append(columns, it.Code)
	}
	columns = append(columns, marks.Exam)
	for _, row := range s.Rows {
		for _, item := range columns {
			name := cellName(row.ID, item)
			if !r.PostForm.Has(name) {
				continue
			}
			raw := strings.TrimSpace(r.PostFormValue(name))
			f.Values[name] = raw
			if strings.EqualFold(raw, stored.Values[name]) {
				continue
			}
			e := marks.Entry{StudentID: row.ID, Item: item}
			switch strings.ToUpper(raw) {
			case "":
			case "ABS", "EXC":
				e.Flag = marks.Flag(strings.ToUpper(raw))
				f.Values[name] = string(e.Flag)
			default:
				t, ok := marks.ParseTenths(raw)
				max, _ := s.Max(item)
				switch {
				case !ok:
					f.Errs[name] = v.T("web.marks.err.number")
					continue
				case t > max:
					f.Errs[name] = strconvReplace(v.T("web.marks.err.max"), "{max}", max.String())
					continue
				}
				e.Score = &t
			}
			entries = append(entries, e)
		}
	}
	if len(f.Errs) > 0 {
		w.Header().Set("HX-Replace-Url", "/admin/marks/"+id.String())
		h.renderSheet(w, r, http.StatusUnprocessableEntity, &f, nil, nil, count(v.T(plural(len(f.Errs), "web.marks.fix_one", "web.marks.fix")), len(f.Errs)))
		return
	}
	if len(entries) > 0 {
		if _, err := h.d.Marks.Enter(ctx, id, entries); err != nil {
			if denied(err) {
				h.problem(w, r, err)
				return
			}
			w.Header().Set("HX-Replace-Url", "/admin/marks/"+id.String())
			h.renderSheet(w, r, http.StatusUnprocessableEntity, &f, nil, nil, message(v.Locale, err))
			return
		}
	}
	redirect(w, r, "/admin/marks/"+id.String()+"?done=saved")
}

// saveItems replaces the CA items; a row with no code is left out.
func (h *handlers) saveItems(w http.ResponseWriter, r *http.Request) {
	id, ok := h.sheetID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.marks.title")
	f := &itemsForm{Errs: map[string]string{}}
	var items []marks.Item
	for i := 0; i < marks.MaxItems+2; i++ {
		k := "i" + strconv.Itoa(i) + "."
		if !r.PostForm.Has(k + "code") {
			break
		}
		row := itemRow{Code: strings.TrimSpace(r.PostFormValue(k + "code")), Name: strings.TrimSpace(r.PostFormValue(k + "name")),
			Max: strings.TrimSpace(r.PostFormValue(k + "max"))}
		if row.Code == "" && row.Name == "" && row.Max == "" {
			continue
		}
		f.Rows = append(f.Rows, row)
		max, ok := marks.ParseTenths(row.Max)
		if !ok {
			f.Errs[k+"max"] = v.T("web.marks.err.number")
			continue
		}
		items = append(items, marks.Item{Code: row.Code, Name: row.Name, Max: max})
	}
	if len(f.Errs) == 0 {
		_, err := h.d.Marks.SetItems(r.Context(), id, formVersion(r), items)
		if err == nil {
			redirect(w, r, "/admin/marks/"+id.String()+"?done=items")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Errs["form"] = message(v.Locale, err)
	}
	for len(f.Rows) < marks.MaxItems && len(f.Rows) < 3 {
		f.Rows = append(f.Rows, itemRow{})
	}
	w.Header().Set("HX-Replace-Url", "/admin/marks/"+id.String()+"?items=1")
	h.renderSheet(w, r, http.StatusUnprocessableEntity, nil, f, nil, "")
}

// sheetAction runs submit or approve, then shows the sheet with done, or why not.
func (h *handlers) sheetAction(w http.ResponseWriter, r *http.Request, done string, do func(ctx context.Context, id uuid.UUID, version int) error) {
	id, ok := h.sheetID(w, r)
	if !ok {
		return
	}
	if err := do(r.Context(), id, formVersion(r)); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.marks.title")
		w.Header().Set("HX-Replace-Url", "/admin/marks/"+id.String())
		h.renderSheet(w, r, http.StatusUnprocessableEntity, nil, nil, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/marks/"+id.String()+"?done="+done)
}

func (h *handlers) submitMarks(w http.ResponseWriter, r *http.Request) {
	h.sheetAction(w, r, "submitted", func(ctx context.Context, id uuid.UUID, version int) error {
		_, err := h.d.Marks.Submit(ctx, id, version)
		return err
	})
}

func (h *handlers) approveMarks(w http.ResponseWriter, r *http.Request) {
	h.sheetAction(w, r, "approved", func(ctx context.Context, id uuid.UUID, version int) error {
		_, err := h.d.Marks.Approve(ctx, id, version, "")
		return err
	})
}

func (h *handlers) returnMarks(w http.ResponseWriter, r *http.Request) {
	id, ok := h.sheetID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.marks.title")
	f := returnForm{Comment: strings.TrimSpace(r.PostFormValue("comment"))}
	if f.Comment == "" {
		f.Err = v.T("web.marks.return.required")
	} else {
		_, err := h.d.Marks.Return(r.Context(), id, formVersion(r), f.Comment)
		if err == nil {
			redirect(w, r, "/admin/marks/"+id.String()+"?done=returned")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Err = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", "/admin/marks/"+id.String()+"?return=1")
	h.renderSheet(w, r, http.StatusUnprocessableEntity, nil, nil, &f, "")
}

// ---------- words the templates share ----------

func marksStatus(v web.View, status string, returned bool) (string, c.Tone) {
	if returned {
		return v.T("web.marks.status.returned"), c.Warning
	}
	tone := map[string]c.Tone{"not_started": c.Neutral, "draft": c.Neutral, "at_hod": c.Warning, "at_dean": c.Warning, "approved": c.Success}[status]
	return v.T("web.marks.status." + status), tone
}

func sheetTitle(v web.View, s marks.View) string {
	if v.Locale == "fr" && s.Offering.TitleFR != "" {
		return s.Offering.TitleFR
	}
	return s.Offering.TitleEN
}

func offeringTitle(v web.View, o marks.Offering) string {
	if v.Locale == "fr" && o.TitleFR != "" {
		return o.TitleFR
	}
	return o.TitleEN
}

func sheetHref(s marks.View, extra string) string { return "/admin/marks/" + s.ID.String() + extra }

// marksProblem says one problem in words.
func marksProblem(v web.View, p marks.Problem) string {
	repl := []string{}
	for k, val := range p.Params {
		repl = append(repl, "{"+k+"}", anyText(val))
	}
	return strconvReplace(v.T("web.marks.problem."+p.Code), repl...)
}

func anyText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	}
	return ""
}

// gradeLetters orders the grades of a sheet's summary: A, B+, B, C+ …
func gradeLetters(by map[string]int) []string {
	out := make([]string, 0, len(by))
	for l := range by {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b string) int {
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		rank := func(s string) int {
			switch {
			case strings.HasSuffix(s, "+"):
				return 0
			case strings.HasSuffix(s, "-"):
				return 2
			}
			return 1
		}
		return rank(a) - rank(b)
	})
	return out
}

// barHeight scales a count to the tallest bar (60 high).
func barHeight(n, most int) int {
	if most == 0 {
		return 0
	}
	return max(2, n*60/most)
}

func mostOf(by map[string]int) int {
	m := 0
	for _, n := range by {
		m = max(m, n)
	}
	return m
}

func meanText(m *float64) string {
	if m == nil {
		return "—"
	}
	return strconv.FormatFloat(*m, 'f', 1, 64)
}

func tenthsText(t *marks.Tenths) string {
	if t == nil {
		return "—"
	}
	return t.String()
}

// waitingOn names who a sheet under review waits on.
func waitingOn(v web.View, s marks.View) string {
	return v.T("web.marks.waiting." + string(s.Status))
}

func marksApproveLabel(v web.View, s marks.View) string {
	if s.Status == marks.StatusAtHOD {
		return v.T("web.marks.approve_hod")
	}
	return v.T("web.marks.approve")
}

// sheetMeta: "3 students · CA /30 · exam /70".
func sheetMeta(v web.View, s marks.View) string {
	return strconvReplace(v.T("web.marks.meta"), "{n}", strconv.Itoa(len(s.Rows)), "{ca}", strconv.Itoa(s.CAWeight), "{exam}", strconv.Itoa(s.ExamWeight))
}

// gridFoot: "2 of 3 complete · 1 excused".
func gridFoot(v web.View, s marks.View) string {
	return strconvReplace(v.T("web.marks.grid_foot"), "{done}", strconv.Itoa(s.Summary.Complete+s.Summary.Excused), "{n}", strconv.Itoa(s.Summary.Students))
}

func gradeTag(outcome string) string {
	switch outcome {
	case "passed":
		return "sage"
	case "compensable":
		return "peach"
	}
	return "rose"
}

// marksHref is the Results page ("" greyed where the app is built without marks).
func marksHref(h *handlers) string {
	if h.d.Marks == nil {
		return ""
	}
	return "/admin/marks"
}
