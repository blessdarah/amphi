package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"io"
	"net/http"
	"strconv"
	"strings"

	"unisys/internal/foundation/orgunit"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/spreadsheet"
	"unisys/web"
)

// Import faculties & departments (P0-03 · Import preview): upload a CSV or XLSX, review a dry run
// with every row error next to the row it's on, then import. Imports are all or nothing (LLD
// decision 10), so a file with errors is fixed in the spreadsheet and uploaded again. The file
// travels between the two steps in the form (base64), so nothing is stored in between.

type importPage struct {
	Kind    string // faculties, departments
	Columns []string
	File    string // its name
	Data    string // base64, for the Import step
	Report  *spreadsheet.Report
	Issues  []importIssue
	Alert   string
}

type importIssue struct {
	Row     int
	Values  []string // the row's cells, in Columns order
	Bad     string   // the column the error is in
	Message string
}

func importKind(k string) string {
	if k == "departments" {
		return k
	}
	return "faculties"
}

func columnsFor(kind string) []string {
	if kind == "departments" {
		return orgunit.DepartmentColumns
	}
	return orgunit.FacultyColumns
}

func (h *handlers) importPage(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.structure.import.title")
	if !h.d.Units.CanManage(r.Context()) {
		h.locked(w, r, v)
		return
	}
	kind := importKind(r.URL.Query().Get("kind"))
	web.Render(w, r, http.StatusOK, v, importPageView(v, h.academicsShell(r, v, "structure"), importPage{Kind: kind, Columns: columnsFor(kind)}))
}

// importUpload is both steps: do=check runs the dry run, do=import saves.
func (h *handlers) importUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.structure.import.title")
	r.Body = http.MaxBytesReader(w, r.Body, 3*spreadsheet.MaxBytes)
	if err := r.ParseMultipartForm(spreadsheet.MaxBytes); err != nil && err != http.ErrNotMultipart {
		_ = r.ParseForm()
	}
	kind := importKind(r.FormValue("kind"))
	p := importPage{Kind: kind, Columns: columnsFor(kind), File: r.FormValue("name")}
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
	w.Header().Set("HX-Replace-Url", "/admin/structure/import?kind="+kind)
	if len(data) == 0 {
		if p.Alert == "" {
			p.Alert = v.T("web.structure.import.pick_file")
		}
		web.Render(w, r, http.StatusUnprocessableEntity, v, importPageView(v, h.academicsShell(r, v, "structure"), p))
		return
	}
	run := h.d.Units.ImportFaculties
	if kind == "departments" {
		run = h.d.Units.ImportDepartments
	}
	dry := r.FormValue("do") != "import"
	rep, err := run(ctx, p.File, bytes.NewReader(data), dry)
	if err != nil && errCode(err) != string(spreadsheet.CodeInvalidRows) {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		p.Alert = message(v.Locale, err)
		web.Render(w, r, http.StatusUnprocessableEntity, v, importPageView(v, h.academicsShell(r, v, "structure"), p))
		return
	}
	if !dry && len(rep.Errors) == 0 {
		to := "/admin/structure?imported=" + strconv.Itoa(len(rep.Created))
		if kind == "departments" {
			to += "&tab=departments"
		}
		redirect(w, r, to)
		return
	}
	p.Report, p.Data = &rep, base64.StdEncoding.EncodeToString(data)
	p.Issues = issues(v, data, p.Columns, rep.Errors)
	status := http.StatusOK
	if len(rep.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	}
	web.Render(w, r, status, v, importPageView(v, h.academicsShell(r, v, "structure"), p))
}

// issues pairs each row error with the row's cells, so the page shows what was in the file.
func issues(v web.View, data []byte, columns []string, errs []spreadsheet.RowError) []importIssue {
	rows := map[int]spreadsheet.Row{}
	if sheet, err := spreadsheet.Read(bytes.NewReader(data)); err == nil {
		for _, r := range sheet.Rows {
			rows[r.Number] = r
		}
	}
	out := make([]importIssue, 0, len(errs))
	for _, e := range errs {
		is := importIssue{Row: e.Row, Bad: e.Column, Message: message(v.Locale, &apperr.Error{Code: e.Code, Params: e.Params})}
		if row, ok := rows[e.Row]; ok {
			for _, c := range columns {
				is.Values = append(is.Values, row.Get(c))
			}
		}
		out = append(out, is)
	}
	return out
}

// importTemplate is the CSV with the header row and one example row.
func (h *handlers) importTemplate(w http.ResponseWriter, r *http.Request) {
	kind := importKind(r.URL.Query().Get("kind"))
	example := []string{"SC", "Faculty of Science", "Faculté des Sciences", "faculty"}
	if kind == "departments" {
		example = []string{"SC", "CSC", "Computer Science", "Informatique"}
	}
	var b strings.Builder
	cw := csv.NewWriter(&b)
	_ = cw.Write(columnsFor(kind))
	_ = cw.Write(example)
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+kind+`-template.csv"`)
	_, _ = w.Write([]byte(b.String()))
}
