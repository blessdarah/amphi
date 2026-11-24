package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/student"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/spreadsheet"
	"unisys/web"
	c "unisys/web/components"
)

// Students → Intake → Matriculation (A-13, Paper P3-13): the ready list of admitted people
// (filled from a CSV or XLSX file), the matricules a batch would issue (nothing reserved), the
// batch with each person's outcome, and bringing existing students over from the old system
// with their matricules (a dry run first). The Registrar does all of it (student.matriculate;
// the system administrator too while the school is onboarding).

type matriculationPage struct {
	Status     string // ready, matriculated, removed
	Q          string
	Rows       []student.Candidate
	Programmes map[uuid.UUID]string
	Imported   int
	Preview    []student.PreviewItem
	Outcomes   []student.BatchItem
	Alert      string
	Tabs       []c.Tab
	Search     c.SearchProps
	FilterBar  c.FilterBarProps
	Pager      c.PagerProps
	Table      web.Table
	Bulk       *c.BulkProps // the Ready tab: the ticked people go to the preview
}

var candidateTabs = []student.CandidateStatus{student.CandidateReady, student.CandidateMatriculated, student.CandidateRemoved}

func (h *handlers) matriculation(w http.ResponseWriter, r *http.Request) {
	p := &matriculationPage{}
	p.Imported, _ = strconv.Atoi(r.URL.Query().Get("imported"))
	h.renderMatriculation(w, r, http.StatusOK, p)
}

// renderMatriculation is the page with the ready list as the query string has it (a preview or
// a batch posts without one: the list's first page). The list pages in SQL: it can hold a whole
// intake.
func (h *handlers) renderMatriculation(w http.ResponseWriter, r *http.Request, status int, p *matriculationPage) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.matriculation.title")
	t := listTable(r, "/admin/matriculation", "imported")
	p.Status, p.Q = t.Get("status"), t.Get("q")
	if !slices.Contains(candidateTabs, student.CandidateStatus(p.Status)) {
		p.Status = string(student.CandidateReady)
	}
	p.Programmes = h.programmeCodes(ctx)
	f := student.CandidateFilter{Status: student.CandidateStatus(p.Status), Query: p.Q}
	if id := idParam(t, "programme"); id != nil && p.Programmes[*id] != "" {
		f.ProgrammeID = id
	}
	counts, err := h.d.Students.CountCandidates(ctx, f.Query)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	total, byStatus, byProgramme := 0, map[student.CandidateStatus]int{}, map[uuid.UUID]int{}
	for _, x := range counts {
		inStatus, inProg := x.Status == f.Status, f.ProgrammeID == nil || x.ProgrammeID == *f.ProgrammeID
		if inStatus && inProg {
			total += x.N
		}
		if inProg {
			byStatus[x.Status] += x.N
		}
		if inStatus {
			byProgramme[x.ProgrammeID] += x.N
		}
	}
	fitPage(&t, total)
	f.Offset = t.Offset()
	rows, _, err := h.d.Students.ListCandidates(ctx, f, t.Size)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Rows = rows
	for i, s := range candidateTabs {
		value := string(s)
		if i == 0 {
			value = "" // ready is the default
		}
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admin.matriculation.tab." + string(s)), Href: t.Href("status", value),
			Count: web.Number(v, byStatus[s]), Active: p.Status == string(s)})
	}
	p.Search = c.SearchProps{Action: t.Path, Value: p.Q, Placeholder: v.T("web.admin.matriculation.search"), Hidden: t.Keep("q")}
	programmes := web.Filter{Key: "programme", Label: v.T("web.admin.window.col.programme")}
	for id, code := range p.Programmes {
		if byProgramme[id] > 0 || (f.ProgrammeID != nil && *f.ProgrammeID == id) {
			programmes.Options = append(programmes.Options, web.FilterValue{Value: id.String(), Label: code, Count: byProgramme[id]})
		}
	}
	sortOptions(&programmes)
	p.FilterBar = t.Filters(v, v.T(plural(total, "web.admin.matriculation.match_one", "web.admin.matriculation.match")), total, programmes)
	p.Pager = t.Pager(v, total, len(rows))
	p.Table = t
	p.readyBulk(v)
	web.Render(w, r, status, v, matriculationView(v, h.studentsShell(r, v, "matriculation"), *p))
}

// readyBulk is the Ready tab's bar (whoever sees the list keeps it: the Registrar): its one
// action posts the ticked people to the preview, whose Matriculate runs the batch.
func (p *matriculationPage) readyBulk(v web.View) {
	if p.Status != string(student.CandidateReady) || len(p.Rows) == 0 {
		return
	}
	p.Bulk = &c.BulkProps{Form: "ready-form", Action: "/admin/matriculation/preview", Hidden: p.Table.Bulk(v),
		Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"),
		Actions: []c.BulkAction{{Label: v.T("web.admin.matriculation.preview"), Value: "preview"}}}
}

// chosen are the candidates ticked on the ready list ("id:version", the shared tick box) or kept
// in the preview ("id").
func chosen(r *http.Request) []uuid.UUID {
	_ = r.ParseForm()
	var out []uuid.UUID
	for _, s := range r.PostForm["id"] {
		s, _, _ = strings.Cut(s, ":")
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// previewMatricules shows what a batch would issue for the people ticked.
func (h *handlers) previewMatricules(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admin.matriculation.title")
	ids := chosen(r)
	p := &matriculationPage{}
	w.Header().Set("HX-Replace-Url", "/admin/matriculation")
	if len(ids) == 0 {
		p.Alert = v.T("web.admin.matriculation.pick_someone")
		h.renderMatriculation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	items, err := h.d.Students.Preview(r.Context(), ids)
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		p.Alert = message(v.Locale, err)
		h.renderMatriculation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	p.Preview = items
	h.renderMatriculation(w, r, http.StatusOK, p)
}

// matriculateBatch issues matricules, accounts and records; each person's outcome is shown. A
// batch that stopped part-way is safe to run again.
func (h *handlers) matriculateBatch(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admin.matriculation.title")
	ids := chosen(r)
	p := &matriculationPage{}
	w.Header().Set("HX-Replace-Url", "/admin/matriculation")
	if len(ids) == 0 {
		p.Alert = v.T("web.admin.matriculation.pick_someone")
		h.renderMatriculation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	items, err := h.d.Students.Matriculate(r.Context(), ids)
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		p.Alert = message(v.Locale, err)
		h.renderMatriculation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	p.Outcomes = items
	h.renderMatriculation(w, r, http.StatusOK, p)
}

func outcomeTone(o string) string {
	switch o {
	case "matriculated", "readmitted":
		return "success"
	case "already":
		return "info"
	}
	return "danger"
}

// ---------- importing: the ready list, or existing students ----------

// studentImport is the two-step import (check, then import) for the ready list (candidates) and
// for students brought over from the old system (migration). The file travels in the form.
type studentImport struct {
	Kind       string // candidates, migration
	Columns    []string
	File       string
	Data       string
	Report     *spreadsheet.Report
	Issues     []importIssue
	Skipped    int
	SkipErrors bool
	Alert      string
}

func importKindOf(r *http.Request) string {
	if strings.HasSuffix(r.URL.Path, "/migrate") || r.FormValue("kind") == "migration" {
		return "migration"
	}
	return "candidates"
}

func studentColumns(kind string) []string {
	if kind == "migration" {
		return student.MigrationColumns
	}
	return student.CandidateColumns
}

func (h *handlers) studentImportPage(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admin.matriculation.title")
	if !h.d.Students.CanMatriculate(r.Context()) {
		h.problem(w, r, forbidden())
		return
	}
	kind := importKindOf(r)
	web.Render(w, r, http.StatusOK, v, studentImportView(v, h.studentsShell(r, v, "matriculation"), studentImport{Kind: kind, Columns: studentColumns(kind)}))
}

// studentImportUpload is both steps: do=check runs the dry run, do=import saves.
func (h *handlers) studentImportUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.matriculation.title")
	r.Body = http.MaxBytesReader(w, r.Body, 3*spreadsheet.MaxBytes)
	if err := r.ParseMultipartForm(spreadsheet.MaxBytes); err != nil && err != http.ErrNotMultipart {
		_ = r.ParseForm()
	}
	kind := importKindOf(r)
	p := studentImport{Kind: kind, Columns: studentColumns(kind), File: r.FormValue("name"), SkipErrors: r.FormValue("skip") == "1"}
	var data []byte
	if file, hdr, err := r.FormFile("file"); err == nil {
		defer func() { _ = file.Close() }()
		data, err = io.ReadAll(io.LimitReader(file, spreadsheet.MaxBytes+1))
		if err != nil {
			p.Alert = message(v.Locale, err)
		}
		p.File = hdr.Filename
	} else if d, err := base64.StdEncoding.DecodeString(r.FormValue("data")); err == nil && len(d) > 0 {
		data = d
	}
	path := "/admin/matriculation/import"
	if kind == "migration" {
		path = "/admin/matriculation/migrate"
	}
	w.Header().Set("HX-Replace-Url", path)
	shell := h.studentsShell(r, v, "matriculation")
	if len(data) == 0 {
		if p.Alert == "" {
			p.Alert = v.T("web.structure.import.pick_file")
		}
		web.Render(w, r, http.StatusUnprocessableEntity, v, studentImportView(v, shell, p))
		return
	}
	dry := r.FormValue("do") != "import"
	var rep spreadsheet.Report
	var err error
	if kind == "migration" {
		var mr student.MigrationReport
		mr, err = h.d.Students.Migrate(ctx, p.File, bytes.NewReader(data), dry, p.SkipErrors)
		rep, p.Skipped = mr.Report, mr.Skipped
	} else {
		rep, err = h.d.Students.ImportCandidates(ctx, p.File, bytes.NewReader(data), dry)
	}
	if err != nil && errCode(err) != string(spreadsheet.CodeInvalidRows) {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		p.Alert = message(v.Locale, err)
		web.Render(w, r, http.StatusUnprocessableEntity, v, studentImportView(v, shell, p))
		return
	}
	if !dry && (len(rep.Errors) == 0 || p.SkipErrors) && len(rep.Created) > 0 {
		if kind == "migration" {
			redirect(w, r, "/admin/students?done=migrated")
			return
		}
		redirect(w, r, "/admin/matriculation?imported="+strconv.Itoa(len(rep.Created)))
		return
	}
	p.Report, p.Data = &rep, base64.StdEncoding.EncodeToString(data)
	p.Issues = issues(v, data, p.Columns, rep.Errors)
	status := http.StatusOK
	if len(rep.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	}
	web.Render(w, r, status, v, studentImportView(v, shell, p))
}

// studentImportTemplate is the CSV with the header row and one example row.
func (h *handlers) studentImportTemplate(w http.ResponseWriter, r *http.Request) {
	kind := "candidates"
	example := []string{"ADM-2026-0001", "Asong", "Brenda", "2007-03-14", "brenda.asong@example.cm", "BSC-CSC", "100", "national", "2026",
		"Bamenda", "F", "Cameroonian", "+237670000000"}
	if r.URL.Query().Get("kind") == "migration" {
		kind = "migration"
		example = []string{"UBa24SC0001", "Asong", "Brenda", "2006-03-14", "brenda.asong@example.cm", "BSC-CSC", "200", "national", "2024",
			"Bamenda", "F", "Cameroonian", "+237670000000", "active", "yes"}
	}
	var b strings.Builder
	cw := csv.NewWriter(&b)
	_ = cw.Write(studentColumns(kind))
	_ = cw.Write(example)
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+kind+`-template.csv"`)
	_, _ = w.Write([]byte(b.String()))
}

func studentReady(p studentImport) int {
	bad := map[int]bool{}
	for _, is := range p.Issues {
		bad[is.Row] = true
	}
	return p.Report.Rows - len(bad)
}

// errOf is a candidate's last failure (its catalogue code) as an error, for message.
func errOf(code string) error { return &apperr.Error{Code: apperr.Code(code)} }
