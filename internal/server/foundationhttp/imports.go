package foundationhttp

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/foundation/course"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/spreadsheet"
)

// Spreadsheet imports (US-M01-06, US-M03-02): upload a CSV or XLSX, check it with
// ?dryRun=true, fix the rows reported, then upload it again to save. The rules live in
// orgunit and course; this file only moves bytes and shapes the report.

// ---------- wire types ----------

type ImportInput struct {
	DryRun  bool `query:"dryRun" default:"false" doc:"Check every row and report, without saving anything"`
	RawBody huma.MultipartFormFiles[struct {
		File huma.FormFile `form:"file" required:"true" contentType:"text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,application/octet-stream" doc:"CSV (UTF-8, comma or semicolon) or XLSX (first sheet). Header in row 1; at most 2 MB and 2000 rows"`
	}]
}

type ImportedItem struct {
	Row  int    `json:"row" doc:"Spreadsheet row number (the header is row 1)"`
	ID   string `json:"id" format:"uuid"`
	Code string `json:"code"`
}

type ImportRowError struct {
	Row     int            `json:"row" example:"3" doc:"Spreadsheet row number (the header is row 1)"`
	Column  string         `json:"column,omitempty" example:"code" doc:"Normalised column name; absent when it concerns the whole row"`
	Code    string         `json:"code" example:"import.duplicate_code" doc:"Stable error code, e.g. import.required, import.not_a_number, import.invalid_value, import.duplicate_code, orgunit.code_taken, course.unknown_department, access.denied"`
	Message string         `json:"message" doc:"Localised (EN/FR) from the request locale"`
	Params  map[string]any `json:"params,omitempty" example:"{\"code\":\"CSC\",\"firstRow\":2}"`
}

type ImportReport struct {
	DryRun   bool             `json:"dryRun"`
	RowsRead int              `json:"rowsRead" doc:"Data rows read; empty rows are skipped"`
	Created  int              `json:"created" doc:"Records created; 0 on a dry run"`
	Items    []ImportedItem   `json:"items" doc:"What was created, in row order; empty on a dry run"`
	Errors   []ImportRowError `json:"errors" doc:"Always empty here: when a row fails the answer is the 422 import.invalid_rows problem, whose params.errors has this shape"`
}

type ImportOutput struct {
	Status int
	Body   ImportReport
}

type TemplateOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

// ---------- operations ----------

// importMaxBody leaves room above spreadsheet.MaxBytes so a file that is slightly too
// large gets the clear import.file_too_large instead of a bare 413.
const importMaxBody = 2*spreadsheet.MaxBytes + 64<<10

const importDescription = "Multipart upload, field `file`: a CSV (UTF-8 with or without BOM, comma or semicolon " +
	"separated) or an XLSX (first sheet). Row 1 is the header; column names are matched case-insensitively, with " +
	"spaces and hyphens read as underscores; unknown columns are ignored; empty rows are skipped. At most 2 MB and 2000 rows. " +
	"Download the exact columns from the matching `/import/template`.\n\n" +
	"Every row is checked with the same rules as creating one item, plus codes repeated in the file and codes " +
	"already taken. **All or nothing**: if any row fails, nothing is saved and the answer is 422 `import.invalid_rows` " +
	"with `params.rowsRead` and `params.errors` (a list of `ImportRowError`: row, column, code, message, params). " +
	"Otherwise every row is saved in one transaction, each with its own audit entry (reason `import: <file name>`) " +
	"and event. `dryRun=true` runs the same checks and answers 200 (or the same 422) without saving.\n\n" +
	"Whole-file problems are 422 too: `import.file_too_large`, `import.too_many_rows`, `import.empty`, `import.not_utf8`, " +
	"`import.unsupported_format` (legacy .xls), `import.unreadable`, `import.duplicate_column`, `import.missing_columns` (params.columns)."

// RegisterImports adds the spreadsheet import operations and their templates to api.
func RegisterImports(api huma.API, units *orgunit.Service, courses *course.Service, programmes *programme.Service) {
	reportSchema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[ImportReport](), true, "ImportReport")
	// Imports sit with the resource they create.
	tags := map[string]string{"/v1/faculties/import": tagFaculties, "/v1/departments/import": tagDepartments,
		"/v1/courses/import": tagCourses, "/v1/programmes/import": tagProgrammes}
	register := func(id, path, summary, extra string, run importFunc, columns []string, example []string) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: path, Tags: []string{tags[path]},
			Summary:       summary,
			Description:   importDescription + extra,
			DefaultStatus: http.StatusCreated,
			MaxBodyBytes:  importMaxBody,
			Responses: map[string]*huma.Response{
				"200": {Description: "Dry run: every row is valid, nothing was saved",
					Content: map[string]*huma.MediaType{"application/json": {Schema: reportSchema}}},
			},
			Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity},
		}, importHandler(run))

		tpl := template(columns, example)
		huma.Register(api, huma.Operation{
			OperationID: id + "Template", Method: http.MethodGet, Path: path + "/template", Tags: []string{tags[path]},
			Summary: "Download the CSV template for " + path + ": the header row and one example row",
			Responses: map[string]*huma.Response{
				"200": {Description: "CSV, UTF-8 with BOM so Excel shows accents",
					Content: map[string]*huma.MediaType{"text/csv": {Schema: &huma.Schema{Type: "string"}}}},
			},
			Errors: []int{http.StatusUnauthorized},
		}, func(context.Context, *struct{}) (*TemplateOutput, error) {
			return &TemplateOutput{ContentType: "text/csv; charset=utf-8",
				ContentDisposition: `attachment; filename="` + id + `.csv"`, Body: tpl}, nil
		})
	}

	register("importFaculties", "/v1/faculties/import", "Import faculties and schools from a spreadsheet (registrar)",
		"\n\nColumns: `code`, `name_en`, `name_fr`, and optionally `type` (`faculty` or `school`, default `faculty`). "+
			"While the institution is being set up the faculties are created active; once it is live they are proposals for the VC.",
		units.ImportFaculties, orgunit.FacultyColumns,
		[]string{"SC", "Faculty of Science", "Faculté des Sciences", "faculty"})

	register("importDepartments", "/v1/departments/import", "Import departments from a spreadsheet (registrar)",
		"\n\nColumns: `faculty_code`, `code`, `name_en`, `name_fr`. `faculty_code` must be an active faculty or school "+
			"already saved (`orgunit.unknown_faculty` otherwise): import faculties first, in a separate upload.",
		units.ImportDepartments, orgunit.DepartmentColumns,
		[]string{"SC", "CSC", "Computer Science", "Informatique"})

	register("importProgrammes", "/v1/programmes/import", "Import programmes from a spreadsheet (HOD of each row's department, or the faculty's Vice-Dean for programmes)",
		"\n\nColumns: `department_code`, `code`, `name_en`, `name_fr`, `cycle` (`licence`, `master` or `doctorat`), "+
			"`qualification_en`, `qualification_fr`, `levels`, `total_credits`, and optionally `mode` (`full_time`, `part_time`, "+
			"`evening` or `distance`, default `full_time`), `min_semester_credits` and `max_semester_credits`. Programmes are drafts "+
			"for the Dean, or active while the institution is being set up. Options and contributing departments are added "+
			"afterwards with PATCH. A row in a department you don't manage is a row error (`access.denied`); a file with no row you may import is 403.",
		programmes.Import, programme.ImportColumns,
		[]string{"CSC", "BSC-CSC", "BSc Computer Science", "Licence en Informatique", "licence", "Bachelor of Science", "Licence en Sciences", "3", "180", "full_time", "", "36"})

	register("importCourses", "/v1/courses/import", "Import courses from a spreadsheet (HOD of each row's department, or registrar)",
		"\n\nColumns: `department_code`, `code`, `title_en`, `title_fr`, `credits`, `lecture_hours`, `tutorial_hours`, "+
			"`practical_hours`, `ca_weight`, `exam_weight`, and optionally `language` (`en`, `fr` or `bilingual`, default `en`) "+
			"and `description`. Empty hours count as 0. A row in a department you don't manage is a row error (`access.denied`); "+
			"a file with no row you may import is 403.",
		courses.Import, course.ImportColumns,
		[]string{"CSC", "CSC301", "Data Structures", "Structures de données", "6", "30", "15", "15", "30", "70", "en", "Lists, trees and graphs"})
}

type importFunc func(ctx context.Context, filename string, file io.Reader, dryRun bool) (spreadsheet.Report, error)

func importHandler(run importFunc) func(context.Context, *ImportInput) (*ImportOutput, error) {
	return func(ctx context.Context, in *ImportInput) (*ImportOutput, error) {
		f := in.RawBody.Data().File
		defer func() { _ = f.Close() }()
		rep, err := run(ctx, f.Filename, f, in.DryRun)
		if err != nil {
			return nil, err
		}
		if len(rep.Errors) > 0 {
			return nil, &apperr.Error{Code: spreadsheet.CodeInvalidRows, Status: http.StatusUnprocessableEntity,
				Params: map[string]any{"rowsRead": rep.Rows, "errors": rowErrors(ctx, rep.Errors)}}
		}
		out := &ImportOutput{Status: http.StatusCreated, Body: ImportReport{DryRun: in.DryRun, RowsRead: rep.Rows,
			Created: len(rep.Created), Items: make([]ImportedItem, 0, len(rep.Created)), Errors: []ImportRowError{}}}
		if in.DryRun {
			out.Status = http.StatusOK
		}
		for _, it := range rep.Created {
			out.Body.Items = append(out.Body.Items, ImportedItem{Row: it.Row, ID: it.ID.String(), Code: it.Code})
		}
		return out, nil
	}
}

func rowErrors(ctx context.Context, errs []spreadsheet.RowError) []ImportRowError {
	locale := i18n.LocaleFrom(ctx)
	out := make([]ImportRowError, 0, len(errs))
	for _, e := range errs {
		out = append(out, ImportRowError{Row: e.Row, Column: e.Column, Code: string(e.Code),
			Message: i18n.T(locale, string(e.Code)), Params: e.Params})
	}
	return out
}

// template is a CSV with the header and one example row, with a BOM so Excel reads it as UTF-8.
func template(columns, example []string) []byte {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	_ = w.Write(columns)
	_ = w.Write(example)
	w.Flush()
	return buf.Bytes()
}
