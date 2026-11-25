//go:build integration

package web

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/staff"
)

// fakeLogins stands in for Keycloak when matriculating (accounts are created there).
type fakeLogins struct {
	mu     sync.Mutex
	logins map[string]staff.Login
}

func (f *fakeLogins) CreateLogin(_ context.Context, _ string, l staff.Login) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sub := uuid.NewString()
	f.logins[sub] = l
	return sub, nil
}
func (f *fakeLogins) SendInvite(context.Context, string, string, time.Duration) error { return nil }
func (f *fakeLogins) UpdateLogin(context.Context, string, string, staff.Login) error  { return nil }
func (f *fakeLogins) SetEnabled(context.Context, string, string, bool) error          { return nil }
func (f *fakeLogins) DeleteLogin(context.Context, string, string) error               { return nil }

// recordsSchool is a throwaway school with a matricule format, a current year, BSc CS and BSc
// Maths with approved curricula, a faculty officer and a Vice-Dean student records.
func recordsSchool(t *testing.T) (*App, string) {
	t.Helper()
	a := integrationApp(t)
	a.UseIdentityProvider(&fakeLogins{logins: map[string]staff.Login{}})
	slug := throwawaySchool(t)
	licenceModules(t, slug, "M06")
	faculty, dept, dept2, prog, prog2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	addPeople(t, a, slug, map[string]string{"officer": "", "vdsr": ""})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		year := time.Now().Year()
		for _, step := range []func() error{
			func() error {
				return exec(`update tenants set enabled_modules = '{M06}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,$3,$4,$5,'published',1,now())`, uuid.New(), tid, fmt.Sprintf("%d/%02d", year, (year+1)%100),
					time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$4,'faculty','SC','Science','Sciences',null),($2,$4,'department','CSC','CS','Info',$1),($3,$4,'department','MAT','Maths','Maths',$1)`, faculty, dept, dept2, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
					($1,$2,$2,0),($1,$3,$3,0),($1,$4,$4,0),($1,$2,$3,1),($1,$2,$4,1)`, tid, faculty, dept, dept2)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, status, activated_at) values
					($1,$3,$4,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time','active',now()),
					($2,$3,$5,'BSC-MAT','Maths','Maths','licence','BSc','Licence',3,180,'full_time','active',now())`, prog, prog2, tid, dept, dept2)
			},
			func() error {
				return exec(`insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status, submitted_at, approved_at, version) values
					($1,$3,$4,$6,1,2020,'x','approved',now(),now(),2),($2,$3,$5,$7,1,2020,'x','approved',now(),now(),2)`, uuid.New(), uuid.New(), tid, prog, prog2, dept, dept2)
			},
			func() error {
				return exec(`insert into institution_profiles (id, tenant_id, acronym, email, website, matricule_format)
					values ($1,$2,'TST','r@test.localhost','https://test.localhost','{YY}{FAC}{SEQ:4}')
					on conflict (tenant_id) do update set matricule_format = excluded.matricule_format`, uuid.New(), tid)
			},
			func() error {
				return exec(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by) values
					($1,$3,$4,'faculty_officer','faculty',$6,'2026-01-01',$4),($2,$3,$5,'vice_dean_student_records','faculty',$6,'2026-01-01',$5)`,
					uuid.New(), uuid.New(), tid, seedID(slug, "user:officer"), seedID(slug, "user:vdsr"), faculty)
			},
		} {
			if err := step(); err != nil {
				return err
			}
		}
		return nil
	})
	return a, slug
}

func uploadStudents(t *testing.T, b browser, path, name, content string, fields ...string) (int, string, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("_csrf", b.csrf)
	for i := 0; i+1 < len(fields); i += 2 {
		_ = w.WriteField(fields[i], fields[i+1])
	}
	fw, _ := w.CreateFormFile("file", name)
	_, _ = fw.Write([]byte(content))
	_ = w.Close()
	return b.send("POST", path, &buf, w.FormDataContentType(), true)
}

// A-13 and A-14 in the web app (Paper P3-13, P3-14): import the ready list, preview and
// matriculate a batch with each person's outcome; the officer enters a suspension, the
// Vice-Dean returns it then approves it, the Registrar records it; existing students come over
// from the old system with a dry run first.
func TestWebMatriculationAndRecords(t *testing.T) {
	a, slug := recordsSchool(t)
	registrar, officer, vdsr := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "officer"), webSession(t, a, slug, "vdsr")
	year := fmt.Sprint(time.Now().Year())
	header := "reference,family_name,given_names,date_of_birth,email,programme_code,level,category,entry_year\n"

	st, body, _ := registrar.get("/admin/matriculation")
	mustStatus(t, "empty list", st, 200, body)
	contains(t, "empty list", body, "Matriculation", "Import the ready list", "Nobody here")
	if st, _, _ := officer.get("/admin/matriculation"); st != 403 {
		t.Fatalf("officer on the ready list: %d", st)
	}
	if st, body, _ := registrar.get("/admin/matriculation/import/template"); st != 200 || !strings.HasPrefix(body, "reference,family_name") {
		t.Fatalf("template: %d", st)
	}

	// The import: a bad row is shown and nothing saved; a good file is checked, then imported.
	bad := header + "ADM-1,Ngwa,Brenda,2006-03-14,brenda@example.com,NOPE,100,national," + year + "\n"
	st, body, _ = uploadStudents(t, registrar, "/admin/matriculation/import", "ready.csv", bad, "do", "check", "kind", "candidates")
	mustStatus(t, "bad file", st, 422, body)
	contains(t, "bad file", body, "programme_code")
	good := header + "ADM-1,Ngwa,Brenda,2006-03-14,brenda@example.com,BSC-CSC,100,national," + year + "\n" +
		"ADM-2,Tabi,Joel,2006-05-02,joel@example.com,BSC-CSC,100,national," + year + "\n"
	st, body, _ = uploadStudents(t, registrar, "/admin/matriculation/import", "ready.csv", good, "do", "check", "kind", "candidates")
	mustStatus(t, "check", st, 200, body)
	contains(t, "check", body, "The check passed", "Import 2")
	data := regexp.MustCompile(`name="data" value="([^"]+)"`).FindStringSubmatch(body)
	if data == nil {
		t.Fatal("no file data to import")
	}
	st, _, to := registrar.post("/admin/matriculation/import", url.Values{"do": {"import"}, "kind": {"candidates"}, "name": {"ready.csv"}, "data": {data[1]}})
	if st != 303 || to != "/admin/matriculation?imported=2" {
		t.Fatalf("import: %d %s", st, to)
	}
	_, body, _ = registrar.get(to)
	contains(t, "ready list", body, "2 people added", "Brenda Ngwa", "Joel Tabi", "ADM-1")
	ids := regexp.MustCompile(`name="id" value="([0-9a-f-]{36}:[0-9]+)" form="ready-form"`).FindAllStringSubmatch(body, -1)
	if len(ids) != 2 {
		t.Fatalf("ids: %v", ids)
	}
	pick := url.Values{"id": {ids[0][1], ids[1][1]}}

	// Preview, then the batch with each outcome.
	if st, body, _ := registrar.post("/admin/matriculation/preview", url.Values{}); st != 422 || !strings.Contains(body, "Tick at least one person") {
		t.Fatalf("empty preview: %d", st)
	}
	st, body, _ = registrar.post("/admin/matriculation/preview", pick)
	mustStatus(t, "preview", st, 200, body)
	contains(t, "preview", body, "Matricules this batch would issue", "Matriculate 2", year[2:]+"SC0001")
	st, body, _ = registrar.post("/admin/matriculation/batch", pick)
	mustStatus(t, "batch", st, 200, body)
	contains(t, "batch", body, "Batch finished", "Matriculated", year[2:]+"SC0001", year[2:]+"SC0002")
	st, body, _ = registrar.post("/admin/matriculation/batch", pick)
	mustStatus(t, "batch again", st, 200, body)
	contains(t, "batch again", body, "Already matriculated")

	// Records: the officer sees both and enters a suspension.
	st, body, _ = officer.get("/admin/students")
	mustStatus(t, "records", st, 200, body)
	contains(t, "records", body, "All students", "Brenda Ngwa", "BSC-CSC", "Active")
	sid := regexp.MustCompile(`href="/admin/students/([0-9a-f-]{36})"`).FindStringSubmatch(body)
	if sid == nil {
		t.Fatal("no record link")
	}
	rec := "/admin/students/" + sid[1]
	st, body, _ = officer.get(rec + "?request=1")
	mustStatus(t, "record", st, 200, body)
	contains(t, "record", body, "New status change", "Send for approval")
	_, body, _ = vdsr.get(rec)
	if strings.Contains(body, "New status change") {
		t.Fatal("the Vice-Dean doesn't enter requests")
	}
	on := time.Now().Format(time.DateOnly)
	st, body, _ = officer.post(rec+"/status-requests", url.Values{"kind": {"suspend"}, "effective": {on}})
	mustStatus(t, "no reason", st, 422, body)
	if st, _, to := officer.post(rec+"/status-requests", url.Values{"kind": {"suspend"}, "reason": {"Misconduct"}, "effective": {on}}); st != 303 || to != rec+"?done=requested" {
		t.Fatalf("request: %d %s", st, to)
	}

	// The Vice-Dean decides it (returning needs a note) and approves it; the Registrar records it.
	st, body, _ = vdsr.get("/admin/students/status-requests")
	mustStatus(t, "queue", st, 200, body)
	contains(t, "queue", body, "Misconduct", "Decide")
	reqID := regexp.MustCompile(`decide=([0-9a-f-]{36})`).FindStringSubmatch(body)
	if reqID == nil {
		t.Fatal("no decide link")
	}
	_, body, _ = officer.get("/admin/students/status-requests")
	if strings.Contains(body, "decide=") {
		t.Fatal("the officer doesn't decide")
	}
	st, body, _ = vdsr.post("/admin/students/status-requests/"+reqID[1]+"/decide", url.Values{"version": {"1"}, "decision": {"return"}})
	mustStatus(t, "return without note", st, 422, body)
	contains(t, "return without note", body, "Add a note")
	if st, _, to := vdsr.post("/admin/students/status-requests/"+reqID[1]+"/decide", url.Values{"version": {"1"}, "decision": {"approve"}, "note": {"ok"}}); st != 303 || to != "/admin/students/status-requests?done=decided" {
		t.Fatalf("approve: %d %s", st, to)
	}
	_, body, _ = registrar.get("/admin/students/status-requests?status=approved")
	contains(t, "to record", body, "Misconduct", "/record")
	if st, _, to := registrar.post("/admin/students/status-requests/"+reqID[1]+"/record", url.Values{"version": {"2"}}); st != 303 || !strings.Contains(to, "done=recorded") {
		t.Fatalf("record: %d %s", st, to)
	}
	_, body, _ = officer.get(rec)
	contains(t, "suspended", body, "Suspended", "Recorded")

	// Existing students from the old system: a dry run, then the import.
	mig := "matricule,family_name,given_names,date_of_birth,email,programme_code,level,category,entry_year\n" +
		"OLD24SC0001,Fon,Desmond,2005-09-02,desmond@example.com,BSC-MAT,200,national,2024\n"
	st, body, _ = uploadStudents(t, registrar, "/admin/matriculation/migrate", "old.csv", mig, "do", "check", "kind", "migration")
	mustStatus(t, "migration dry run", st, 200, body)
	contains(t, "migration dry run", body, "The check passed", "Import 1")
	data = regexp.MustCompile(`name="data" value="([^"]+)"`).FindStringSubmatch(body)
	st, _, to = registrar.post("/admin/matriculation/migrate", url.Values{"do": {"import"}, "kind": {"migration"}, "name": {"old.csv"}, "data": {data[1]}})
	if st != 303 || to != "/admin/students?done=migrated" {
		t.Fatalf("migrate: %d %s", st, to)
	}
	_, body, _ = registrar.get("/admin/students?q=OLD24")
	contains(t, "migrated", body, "Desmond Fon", "OLD24SC0001")
}

// The Students list tables (Paper "09 Tables"): the ready list and the records table page in
// SQL with counts per tab and filter, a filter goes back to page 1, and the queues filter by
// kind and search.
func TestWebStudentTables(t *testing.T) {
	a, slug := recordsSchool(t)
	registrar, officer, vdsr := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "officer"), webSession(t, a, slug, "vdsr")
	year := fmt.Sprint(time.Now().Year())
	var csv strings.Builder
	csv.WriteString("reference,family_name,given_names,date_of_birth,email,programme_code,level,category,entry_year\n")
	for i := 1; i <= 30; i++ {
		prog := "BSC-CSC"
		if i > 20 {
			prog = "BSC-MAT"
		}
		fmt.Fprintf(&csv, "ADM-%02d,Family%02d,Given,2006-03-%02d,s%02d@example.com,%s,100,national,%s\n", i, i, i%28+1, i, prog, year)
	}
	st, body, _ := uploadStudents(t, registrar, "/admin/matriculation/import", "ready.csv", csv.String(), "do", "check", "kind", "candidates")
	mustStatus(t, "check", st, 200, body)
	data := regexp.MustCompile(`name="data" value="([^"]+)"`).FindStringSubmatch(body)
	if data == nil {
		t.Fatal("no file data to import")
	}
	if st, _, to := registrar.post("/admin/matriculation/import", url.Values{"do": {"import"}, "kind": {"candidates"}, "name": {"ready.csv"}, "data": {data[1]}}); st != 303 {
		t.Fatalf("import: %d %s", st, to)
	}

	// The ready list: 25 a page, the next page, a programme filter that resets the page.
	_, body, _ = registrar.get("/admin/matriculation")
	contains(t, "ready list", body, "30 people match", "1–25 of 30", `href="/admin/matriculation?page=2"`, "ADM-01", `class="c-dropdown c-filterbtn"`)
	if strings.Contains(body, "ADM-26") {
		t.Fatal("page 1 shows row 26")
	}
	mat := regexp.MustCompile(`programme=([0-9a-f-]{36})"[^>]*><span class="c-menu__label">BSC-MAT</span>\s*<span class="c-menu__count">10</span>`).FindStringSubmatch(body)
	if mat == nil {
		t.Fatalf("no programme option\n%s", clip(body))
	}
	_, body, _ = registrar.get("/admin/matriculation?page=2")
	contains(t, "ready page 2", body, "26–30 of 30", "ADM-26", "ADM-30", `href="/admin/matriculation"`,
		`href="/admin/matriculation?programme=`+mat[1]+`"`) // the filter link drops the page
	_, body, _ = registrar.get("/admin/matriculation?programme=" + mat[1])
	contains(t, "ready by programme", body, "10 people match", "Programme is", "BSC-MAT", "ADM-21", `href="/admin/matriculation"`)
	_, body, _ = registrar.get("/admin/matriculation?q=Family0&rows=50")
	contains(t, "ready search", body, "9 people match", `name="rows" value="50"`)

	// Matriculate everyone (50 rows a page shows them all).
	_, body, _ = registrar.get("/admin/matriculation?rows=50")
	ids := regexp.MustCompile(`name="id" value="([0-9a-f-]{36}:[0-9]+)" form="ready-form"`).FindAllStringSubmatch(body, -1)
	if len(ids) != 30 {
		t.Fatalf("ids: %d", len(ids))
	}
	pick := url.Values{}
	for _, id := range ids {
		pick.Add("id", id[1])
	}
	st, body, _ = registrar.post("/admin/matriculation/batch", pick)
	mustStatus(t, "batch", st, 200, body)
	_, body, _ = registrar.get("/admin/matriculation")
	contains(t, "after the batch", body, "0 people match")
	_, body, _ = registrar.get("/admin/matriculation?status=matriculated")
	contains(t, "matriculated tab", body, "30 people match")

	// The records table: tab counts, pages, filters by programme and level.
	_, body, _ = officer.get("/admin/students")
	contains(t, "records", body, "30 students match", "1–25 of 30", `href="/admin/students?page=2"`, `href="/admin/students?status=active"`,
		`href="/admin/students?level=100"`, "Faculty")
	_, body, _ = officer.get("/admin/students?page=2&status=active")
	contains(t, "records page 2", body, "26–30 of 30", `href="/admin/students?programme=`+mat[1]+`&amp;status=active"`)
	_, body, _ = officer.get("/admin/students?programme=" + mat[1] + "&level=100&status=active")
	contains(t, "records filtered", body, "10 students match", "Programme is", "Level is", "Clear filters",
		`href="/admin/students?level=100&amp;status=active"`)
	_, body, _ = officer.get("/admin/students?status=suspended")
	contains(t, "records suspended", body, "0 students match", "0–0 of 0")
	_, body, _ = officer.get("/admin/students?q=Family2&level=100")
	contains(t, "records search", body, "10 students match", `name="level" value="100"`)

	// The status changes queue: a kind filter and a search.
	sid := regexp.MustCompile(`href="/admin/students/([0-9a-f-]{36})"`).FindStringSubmatch(body)
	if sid == nil {
		t.Fatal("no record link")
	}
	if st, _, to := officer.post("/admin/students/"+sid[1]+"/status-requests", url.Values{"kind": {"suspend"}, "reason": {"Misconduct"},
		"effective": {time.Now().Format(time.DateOnly)}}); st != 303 {
		t.Fatalf("request: %d %s", st, to)
	}
	_, body, _ = vdsr.get("/admin/students/status-requests")
	contains(t, "requests", body, "1 request matches", `href="/admin/students/status-requests?kind=suspend"`, "Misconduct")
	_, body, _ = vdsr.get("/admin/students/status-requests?q=nobody")
	contains(t, "requests search", body, "0 requests match")
	_, body, _ = vdsr.get("/admin/students/status-requests?kind=suspend&q=Family2")
	contains(t, "requests filtered", body, "1 request matches", "Request is", "Suspend", `href="/admin/students/status-requests?q=Family2"`)
	reqID := regexp.MustCompile(`decide=([0-9a-f-]{36})`).FindStringSubmatch(body)
	if reqID == nil {
		t.Fatal("no decide link")
	}
	// a failed decision comes back to the filtered list with the dialog open
	back := "/admin/students/status-requests?kind=suspend&q=Family2"
	st, body, _ = vdsr.post("/admin/students/status-requests/"+reqID[1]+"/decide", url.Values{"version": {"1"}, "decision": {"return"}, "back": {back}})
	mustStatus(t, "return without note", st, 422, body)
	contains(t, "return without note", body, "Add a note", "Request is", `name="back" value="/admin/students/status-requests?kind=suspend&amp;q=Family2"`)

	// The other queues show their filter bar and pager even when empty.
	_, body, _ = registrar.get("/admin/students/corrections")
	contains(t, "corrections", body, "0 corrections match", `class="c-pager"`, `href="/admin/students/corrections?status=approved"`)
	_, body, _ = officer.get("/admin/students/documents")
	contains(t, "documents", body, "0 documents match", `class="c-pager"`)
}
