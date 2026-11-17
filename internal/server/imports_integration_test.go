//go:build integration

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"unisys/internal/database"
	"unisys/internal/tenancy"
)

// Spreadsheet imports (US-M01-06, US-M03-02) against the seeded database, through the
// real router: multipart upload, all-or-nothing saving, dry runs, per-row scope.

// upload posts content as the multipart field "file".
func (c caller) upload(path, filename string, content []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = w.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Host = c.host
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	c.a.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// letters returns n random upper-case letters: codes are never reused, so each run needs fresh ones.
func letters(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('A' + rand.IntN(26))
	}
	return string(b)
}

func xlsx(t *testing.T, rows ...[]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, r := range rows {
		if err := f.SetSheetRow(f.GetSheetName(0), fmt.Sprintf("A%d", i+1), &r); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// rowErrors returns "row:column:code" for each error of an import.invalid_rows problem.
func rowErrors(t *testing.T, b map[string]any) []string {
	t.Helper()
	p, _ := b["params"].(map[string]any)
	errs, _ := p["errors"].([]any)
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		m := e.(map[string]any)
		if m["message"] == "" || m["message"] == m["code"] {
			t.Errorf("row error without a localised message: %v", m)
		}
		col, _ := m["column"].(string)
		out = append(out, fmt.Sprintf("%v:%s:%s", m["row"], col, m["code"]))
	}
	return out
}

func items(b map[string]any) []map[string]any {
	var out []map[string]any
	for _, it := range b["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

// imported counts audit rows and outbox events for entities, and returns the audit reasons and actions.
func imported(t *testing.T, a *App, tenant string, ids []uuid.UUID) (audits, events int, reasons, actions []string) {
	t.Helper()
	err := a.db.ReadTx(asTenant(t, a, tenant), func(ctx context.Context) error {
		rows, err := database.Conn(ctx).Query(ctx, `select action, coalesce(reason, '') from audit_log where entity_id = any($1) order by action`, ids)
		if err != nil {
			return err
		}
		for rows.Next() {
			var act, r string
			if err := rows.Scan(&act, &r); err != nil {
				return err
			}
			audits++
			actions, reasons = append(actions, act), append(reasons, r)
		}
		rows.Close()
		return connQueryRow(ctx, `select count(*) from outbox_events where aggregate_id = any($1)`, ids).Scan(&events)
	})
	if err != nil {
		t.Fatal(err)
	}
	return audits, events, reasons, actions
}

func idsOf(t *testing.T, b map[string]any) []uuid.UUID {
	var out []uuid.UUID
	for _, it := range items(b) {
		out = append(out, uuid.MustParse(it["id"].(string)))
	}
	return out
}

func TestImportFacultiesAndDepartments(t *testing.T) {
	a := integrationApp(t)
	registrar, student := as(t, a, "uba", "registrar"), as(t, a, "uba", "student01")
	p := "I" + letters(3) // fresh prefix per run; codes are 2-8 characters
	good := fmt.Sprintf("code,name_en,name_fr,type\n%sA,Faculty of Law,Faculté de Droit,\n%sB,School of Mines,École des Mines,school\n", p, p)

	if st, b := student.upload("/v1/faculties/import", "f.csv", []byte(good)); st != 403 {
		t.Fatalf("student: %d %v", st, b)
	}

	// dry run: same checks, nothing saved
	st, b := registrar.upload("/v1/faculties/import?dryRun=true", "f.csv", []byte(good))
	if st != 200 || b["dryRun"] != true || b["rowsRead"].(float64) != 2 || b["created"].(float64) != 0 || len(b["items"].([]any)) != 0 {
		t.Fatalf("dry run: %d %v", st, b)
	}
	if st, b := student.do("GET", "/v1/faculties?q="+p, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("dry run saved something: %d %v", st, b)
	}

	// one bad row among good ones: 422, every error with its row number, nothing saved
	bad := good + fmt.Sprintf("SC,Science again,Sciences encore,\n%sA,Duplicate,Doublon,\n%sC,,Sans nom,college\n", p, p)
	st, b = registrar.upload("/v1/faculties/import", "f.csv", []byte(bad))
	want := "4:code:orgunit.code_taken 5:code:import.duplicate_code 6:name_en:import.required"
	if got := strings.Join(rowErrors(t, b), " "); st != 422 || b["code"] != "import.invalid_rows" || got != want {
		t.Fatalf("bad rows: %d %v\n got %s\nwant %s", st, b, got, want)
	}
	if st, b := student.do("GET", "/v1/faculties?q="+p, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("a failed import saved something: %d %v", st, b)
	}

	// a good file at a live school: 201, proposals for the VC, one audit row and event each
	st, b = registrar.upload("/v1/faculties/import", `C:\fakepath\faculties.csv`, []byte(good))
	if st != 201 || b["created"].(float64) != 2 || items(b)[0]["code"] != p+"A" || items(b)[1]["row"].(float64) != 3 {
		t.Fatalf("import: %d %v", st, b)
	}
	for _, it := range items(b) {
		if st, f := student.do("GET", "/v1/faculties/"+it["id"].(string), nil); st != 200 || f["status"] != "proposed" {
			t.Fatalf("live school import is a proposal: %d %v", st, f)
		}
	}
	audits, events, reasons, actions := imported(t, a, "uba", idsOf(t, b))
	if audits != 2 || events != 2 || reasons[0] != "import: faculties.csv" || actions[0] != "orgunit.propose" {
		t.Fatalf("audit %d %v %v, events %d", audits, reasons, actions, events)
	}

	// departments by faculty code, from an XLSX; a proposed faculty is not a parent yet
	st, b = registrar.upload("/v1/departments/import", "d.xlsx", xlsx(t,
		[]any{"Faculty Code", "Code", "Name EN", "Name FR"},
		[]any{"sc", p + "D", "Robotics", "Robotique"},
		[]any{p + "A", p + "E", "Civil Law", "Droit civil"}))
	if got := strings.Join(rowErrors(t, b), " "); st != 422 || got != "3:faculty_code:orgunit.unknown_faculty" {
		t.Fatalf("department under a proposal: %d %v", st, b)
	}
	st, b = registrar.upload("/v1/departments/import", "d.xlsx", xlsx(t,
		[]any{"Faculty Code", "Code", "Name EN", "Name FR"},
		[]any{"sc", p + "D", "Robotics", "Robotique"},
		[]any{"SC", p + "E", "Optics", "Optique"}))
	if st != 201 || b["created"].(float64) != 2 {
		t.Fatalf("departments: %d %v", st, b)
	}
	d := items(b)[0]
	if st, dep := student.do("GET", "/v1/departments/"+d["id"].(string), nil); st != 200 || dep["status"] != "active" || dep["code"] != p+"D" {
		t.Fatalf("department: %d %v", st, dep)
	}
	if audits, events, _, _ := imported(t, a, "uba", idsOf(t, b)); audits != 2 || events != 2 {
		t.Fatalf("department audit %d, events %d", audits, events)
	}
}

// While a school is being set up its imported faculties are active straight away.
func TestImportAtOnboardingSchool(t *testing.T) {
	a := integrationApp(t)
	if tn := tenantBySlug(t, a, "newu"); tn.Status != tenancy.StatusOnboarding {
		t.Skipf("newu is %s, not onboarding (it went live in this database): nothing to check", tn.Status)
	}
	registrar := as(t, a, "newu", "registrar")
	p := "N" + letters(3)
	// French-locale Excel: semicolons, BOM, CRLF
	file := fmt.Sprintf("\xEF\xBB\xBFcode;name_en;name_fr\r\n%sF;Faculty of Science;Faculté des Sciences\r\n", p)
	st, b := registrar.upload("/v1/faculties/import", "facultés.csv", []byte(file))
	if st != 201 || b["created"].(float64) != 1 {
		t.Fatalf("import: %d %v", st, b)
	}
	id := items(b)[0]["id"].(string)
	if st, f := registrar.do("GET", "/v1/faculties/"+id, nil); st != 200 || f["status"] != "active" || f["proposedBy"] != nil {
		t.Fatalf("onboarding import is active: %d %v", st, f)
	}
	if _, _, reasons, actions := imported(t, a, "newu", idsOf(t, b)); reasons[0] != "import: facultés.csv" || actions[0] != "orgunit.create" {
		t.Fatalf("audit %v %v", reasons, actions)
	}
	// so departments can go under it in the next upload
	st, b = registrar.upload("/v1/departments/import", "d.csv", []byte(fmt.Sprintf("faculty_code;code;name_en;name_fr\n%sF;%sP;Physics;Physique\n", p, p)))
	if st != 201 || b["created"].(float64) != 1 {
		t.Fatalf("departments: %d %v", st, b)
	}
}

func TestImportCourses(t *testing.T) {
	a := integrationApp(t)
	hod, registrar := as(t, a, "uba", "hod_csc"), as(t, a, "uba", "registrar")
	p := "I" + letters(3) // + 3 digits makes a course code
	header := "department_code;code;title_en;title_fr;credits;lecture_hours;tutorial_hours;practical_hours;ca_weight;exam_weight;language;description\n"
	row := func(dept, code string) string {
		return fmt.Sprintf("%s;%s;Course %s;Cours %s;6;30;15;15;30;70;;Notes, with a comma\n", dept, code, code, code)
	}

	// the HOD of CSC can't import a MAT course: a row error, and nothing else is saved
	st, b := hod.upload("/v1/courses/import", "c.csv", []byte(header+row("CSC", p+"101")+row("MAT", p+"102")))
	if got := strings.Join(rowErrors(t, b), " "); st != 422 || got != "3:department_code:access.denied" {
		t.Fatalf("other department: %d %v", st, b)
	}
	if st, b := hod.do("GET", "/v1/courses?q="+p, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("a failed import saved something: %d %v", st, b)
	}
	// only rows outside their scope: refused as a whole
	if st, b := hod.upload("/v1/courses/import", "c.csv", []byte(header+row("MAT", p+"102"))); st != 403 {
		t.Fatalf("no row in scope: %d %v", st, b)
	}

	// dry run, then the real thing (semicolon CSV)
	good := []byte(header + row("csc", p+"101") + row("CSC", p+"103"))
	if st, b := hod.upload("/v1/courses/import?dryRun=true", "c.csv", good); st != 200 || b["created"].(float64) != 0 {
		t.Fatalf("dry run: %d %v", st, b)
	}
	st, b = hod.upload("/v1/courses/import", "courses.csv", good)
	if st != 201 || b["created"].(float64) != 2 {
		t.Fatalf("import: %d %v", st, b)
	}
	if st, c := hod.do("GET", "/v1/courses/"+items(b)[0]["id"].(string), nil); st != 200 || c["code"] != p+"101" ||
		c["language"] != "en" || c["description"] != "Notes, with a comma" || c["credits"].(float64) != 6 {
		t.Fatalf("course: %d %v", st, c)
	}
	audits, events, reasons, _ := imported(t, a, "uba", idsOf(t, b))
	if audits != 2 || events != 2 || reasons[0] != "import: courses.csv" {
		t.Fatalf("audit %d %v, events %d", audits, reasons, events)
	}

	// the same codes again are taken; the registrar may import into any department (XLSX)
	st, b = registrar.upload("/v1/courses/import", "c.xlsx", xlsx(t,
		[]any{"department_code", "code", "title_en", "title_fr", "credits", "lecture_hours", "tutorial_hours", "practical_hours", "ca_weight", "exam_weight"},
		[]any{"CSC", p + "101", "Again", "Encore", 6, 30, 15, 15, 30, 70},
		[]any{"MAT", p + "201", "Algebra", "Algèbre", 5, 30, 15, 0, 40, 60}))
	if got := strings.Join(rowErrors(t, b), " "); st != 422 || got != "2:code:course.code_taken" {
		t.Fatalf("taken: %d %v", st, b)
	}
	st, b = registrar.upload("/v1/courses/import", "c.xlsx", xlsx(t,
		[]any{"department_code", "code", "title_en", "title_fr", "credits", "lecture_hours", "tutorial_hours", "practical_hours", "ca_weight", "exam_weight"},
		[]any{"MAT", p + "201", "Algebra", "Algèbre", 5, 30, 15, 0, 40, 60}))
	if st != 201 || b["created"].(float64) != 1 || items(b)[0]["code"] != p+"201" {
		t.Fatalf("xlsx import: %d %v", st, b)
	}

	// whole-file problems
	if st, b := registrar.upload("/v1/courses/import", "c.csv", []byte("department_code,code\nCSC,X\n")); st != 422 || b["code"] != "import.missing_columns" {
		t.Fatalf("missing columns: %d %v", st, b)
	}
	if st, b := registrar.upload("/v1/courses/import", "c.xls", []byte("\xD0\xCF\x11\xE0old")); st != 422 || b["code"] != "import.unsupported_format" {
		t.Fatalf("xls: %d %v", st, b)
	}
}

func TestImportTemplates(t *testing.T) {
	a := integrationApp(t)
	hod := as(t, a, "uba", "hod_csc")
	for path, head := range map[string]string{
		"/v1/faculties/import/template":   "code,name_en,name_fr,type",
		"/v1/departments/import/template": "faculty_code,code,name_en,name_fr",
		"/v1/courses/import/template":     "department_code,code,title_en,title_fr,credits,lecture_hours,tutorial_hours,practical_hours,ca_weight,exam_weight,language,description",
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = hod.host
		req.Header.Set("Authorization", "Bearer "+hod.token)
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, req)
		lines := strings.Split(strings.TrimPrefix(rec.Body.String(), "\xEF\xBB\xBF"), "\n")
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || lines[0] != head || len(lines) != 3 {
			t.Fatalf("%s: %d %q %q", path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}
}
