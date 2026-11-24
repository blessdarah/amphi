//go:build integration

package web

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The Students queues' bulk actions (Paper "09 Tables"): the ready list's tick boxes go to the
// preview; documents are accepted or rejected, corrections decided and status changes decided
// and recorded many at once, each row by its own service call. A row changed since the page was
// loaded is reported by the name staff know and left alone, a reason is asked for where the
// single action asks for one, and who may not take the action gets no bar and can't post one.
func TestWebStudentQueuesBulk(t *testing.T) {
	a, slug := recordsSchool(t)
	registrar, officer, vdsr := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "officer"), webSession(t, a, slug, "vdsr")
	year := fmt.Sprint(time.Now().Year())

	// The ready list: the shared tick boxes and bar, whose one action is the preview.
	people := "reference,family_name,given_names,date_of_birth,email,programme_code,level,category,entry_year\n" +
		"ADM-1,Ngwa,Brenda,2006-03-14,brenda@example.com,BSC-CSC,100,national," + year + "\n" +
		"ADM-2,Tabi,Joel,2006-05-02,joel@example.com,BSC-CSC,100,national," + year + "\n" +
		"ADM-3,Fon,Desmond,2006-07-09,desmond@example.com,BSC-CSC,100,national," + year + "\n"
	st, body, _ := uploadStudents(t, registrar, "/admin/matriculation/import", "ready.csv", people, "do", "check", "kind", "candidates")
	mustStatus(t, "check", st, 200, body)
	data := first(t, `name="data" value="([^"]+)"`, body)
	if st, _, to := registrar.post("/admin/matriculation/import", url.Values{"do": {"import"}, "kind": {"candidates"}, "name": {"ready.csv"}, "data": {data}}); st != 303 {
		t.Fatalf("import: %d %s", st, to)
	}
	_, body, _ = registrar.get("/admin/matriculation")
	contains(t, "ready list", body, `<form class="c-bulk" id="ready-form" method="post" action="/admin/matriculation/preview"`,
		`class="c-bulk__box c-bulk__all" type="checkbox" form="ready-form"`, `name="do" value="preview"`)
	ticks := regexp.MustCompile(`name="id" value="([0-9a-f-]{36}:1)" form="ready-form"`).FindAllStringSubmatch(body, -1)
	if len(ticks) != 3 {
		t.Fatalf("ready ticks: %d", len(ticks))
	}
	if _, body, _ := registrar.get("/admin/matriculation?status=matriculated"); strings.Contains(body, `id="ready-form"`) {
		t.Fatal("a bar on the Matriculated tab")
	}
	pick := url.Values{"do": {"preview"}, "back": {"/admin/matriculation"}}
	for _, m := range ticks {
		pick.Add("id", m[1])
	}
	st, body, _ = registrar.post("/admin/matriculation/preview", pick)
	mustStatus(t, "preview", st, 200, body)
	contains(t, "preview", body, "Matriculate 3")
	batch := url.Values{}
	for _, m := range regexp.MustCompile(`type="hidden" name="id" value="([0-9a-f-]{36})"`).FindAllStringSubmatch(body, -1) {
		batch.Add("id", m[1])
	}
	st, body, _ = registrar.post("/admin/matriculation/batch", batch)
	mustStatus(t, "batch", st, 200, body)
	contains(t, "batch", body, "Batch finished", year[2:]+"SC0003")

	// the three students, by family name: id and matricule
	type stu struct {
		ID        uuid.UUID
		Matricule string
	}
	students := map[string]stu{}
	reqs := map[string]uuid.UUID{} // a requirement per student's document
	file := uuid.New()
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		rows, err := tx.Query(ctx, `select s.id, s.matricule, p.family_name from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
			where s.tenant_id = $1`, tid)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s stu
			var family string
			if err := rows.Scan(&s.ID, &s.Matricule, &family); err != nil {
				return err
			}
			students[family] = s
		}
		rows.Close()
		if _, err := tx.Exec(ctx, `insert into files (id, tenant_id, owner_id, purpose, object_key, file_name, content_type, size_bytes, status, created_at, uploaded_at)
			values ($1,$2,$3,'document',$4,'proof.png','image/png',100,'clean',now(),now())`, file, tid, uuid.New(), "test/"+file.String()); err != nil {
			return err
		}
		req := uuid.New()
		if _, err := tx.Exec(ctx, `insert into document_requirements (id, tenant_id, code, name_en, name_fr, required, created_at, updated_at)
			values ($1,$2,'birth_certificate','Birth certificate','Acte de naissance',true,now(),now())`, req, tid); err != nil {
			return err
		}
		for family, s := range students {
			id := uuid.New()
			reqs[family] = id
			if _, err := tx.Exec(ctx, `insert into document_submissions (id, tenant_id, student_id, requirement_id, file_id, status, version, created_at, updated_at)
				values ($1,$2,$3,$4,$5,'uploaded',1,now(),now())`, id, tid, s.ID, req, file); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into record_corrections (id, tenant_id, student_id, field, old_value, new_value, reason, proof_file_id, requested_by, version, created_at, updated_at)
				values ($1,$2,$3,'family_name',$4,$5,'Birth certificate',$6,$7,1,now(),now())`, uuid.New(), tid, s.ID, family, family+"-Achu", file, uuid.New()); err != nil {
				return err
			}
		}
		return nil
	})
	if len(students) != 3 {
		t.Fatalf("students: %v", students)
	}
	name := func(family string) string {
		given := map[string]string{"Ngwa": "Brenda", "Tabi": "Joel", "Fon": "Desmond"}[family]
		return students[family].Matricule + " · " + given + " " + family
	}
	statusOf := func(table string, id uuid.UUID) string {
		t.Helper()
		var s string
		owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
			return tx.QueryRow(ctx, `select status from `+table+` where tenant_id = $1 and id = $2`, tid, id).Scan(&s)
		})
		return s
	}
	box := func(id uuid.UUID, version int) string { return id.String() + ":" + strconv.Itoa(version) }

	// ---- documents: the faculty officer reviews
	if _, body, _ := vdsr.get("/admin/students/documents"); strings.Contains(body, `id="documents-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatal("the Vice-Dean gets the documents bar")
	}
	st, body, _ = officer.get("/admin/students/documents?q=" + year[2:])
	mustStatus(t, "documents", st, 200, body)
	contains(t, "documents", body, `<form class="c-bulk" id="documents-bulk" method="post" action="/admin/students/documents/bulk"`,
		`value="`+box(reqs["Ngwa"], 1)+`" form="documents-bulk"`, `name="back" value="/admin/students/documents?q=`+year[2:]+`"`, "Reject selected")
	// who may not review can't post one
	vdsr.post("/admin/students/documents/bulk", url.Values{"do": {"accept"}, "id": {box(reqs["Ngwa"], 1)}})
	if s := statusOf("document_submissions", reqs["Ngwa"]); s != "uploaded" {
		t.Fatalf("the Vice-Dean accepted a document: %s", s)
	}
	back := "/admin/students/documents?q=" + year[2:]
	st, body, _ = officer.post("/admin/students/documents/bulk", url.Values{"do": {"accept"}, "back": {back},
		"id": {box(reqs["Ngwa"], 1), box(reqs["Tabi"], 4), "nonsense"}})
	mustStatus(t, "bulk accept", st, 200, body)
	contains(t, "bulk accept", body, "1 document accepted", "1 couldn&#39;t be done", students["Tabi"].Matricule+" · ", "Joel", "Birth certificate",
		"It changed since you loaded the page", `name="back" value="`+strings.ReplaceAll(back, "&", "&amp;")+`"`)
	if statusOf("document_submissions", reqs["Ngwa"]) != "accepted" || statusOf("document_submissions", reqs["Tabi"]) != "uploaded" {
		t.Fatal("bulk accept: wrong rows changed")
	}
	_, body, _ = officer.post("/admin/students/documents/bulk", url.Values{"do": {"reject"}, "back": {back}, "id": {box(reqs["Tabi"], 1)}})
	contains(t, "reject without a reason", body, "Say why it&#39;s rejected.")
	if statusOf("document_submissions", reqs["Tabi"]) != "uploaded" {
		t.Fatal("rejected without a reason")
	}
	_, body, _ = officer.post("/admin/students/documents/bulk", url.Values{"do": {"reject"}, "reason": {"Unreadable scan"}, "back": {back},
		"id": {box(reqs["Tabi"], 1), box(reqs["Fon"], 1)}})
	contains(t, "bulk reject", body, "2 documents rejected")
	if statusOf("document_submissions", reqs["Fon"]) != "rejected" {
		t.Fatal("bulk reject")
	}
	if st, _, to := officer.post("/admin/students/documents/bulk", url.Values{"do": {"delete"}, "back": {back}}); st != 303 || to != back {
		t.Fatalf("unknown action: %d %s", st, to)
	}

	// ---- corrections: the Registrar decides
	corr := map[string]uuid.UUID{}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for family, s := range students {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `select id from record_corrections where tenant_id = $1 and student_id = $2`, tid, s.ID).Scan(&id); err != nil {
				return err
			}
			corr[family] = id
		}
		return nil
	})
	if st, body, _ := officer.get("/admin/students/corrections"); strings.Contains(body, `id="corrections-bulk"`) {
		t.Fatalf("the officer gets the corrections bar: %d", st)
	}
	st, body, _ = registrar.get("/admin/students/corrections")
	mustStatus(t, "corrections", st, 200, body)
	contains(t, "corrections", body, `action="/admin/students/corrections/bulk"`, `value="`+box(corr["Ngwa"], 1)+`" form="corrections-bulk"`,
		`name="do" value="ask"`, "Refuse selected")
	officer.post("/admin/students/corrections/bulk", url.Values{"do": {"approve"}, "id": {box(corr["Ngwa"], 1)}})
	if s := statusOf("record_corrections", corr["Ngwa"]); s != "submitted" {
		t.Fatalf("the officer decided a correction: %s", s)
	}
	st, body, _ = registrar.post("/admin/students/corrections/bulk", url.Values{"do": {"approve"}, "back": {"/admin/students/corrections"},
		"id": {box(corr["Ngwa"], 1), box(corr["Tabi"], 3)}})
	mustStatus(t, "bulk approve corrections", st, 200, body)
	contains(t, "bulk approve corrections", body, "1 correction approved", "1 couldn&#39;t be done", name("Tabi")+" · Family name", "It changed since")
	if statusOf("record_corrections", corr["Ngwa"]) != "approved" || statusOf("record_corrections", corr["Tabi"]) != "submitted" {
		t.Fatal("bulk approve corrections: wrong rows changed")
	}
	_, body, _ = registrar.post("/admin/students/corrections/bulk", url.Values{"do": {"ask"}, "id": {box(corr["Tabi"], 1)}})
	contains(t, "ask without a note", body, "Add a note: the requester reads it.", name("Tabi"))
	_, body, _ = registrar.post("/admin/students/corrections/bulk", url.Values{"do": {"ask"}, "reason": {"A clearer scan, please"}, "id": {box(corr["Tabi"], 1)}})
	contains(t, "bulk ask", body, "More asked for on 1 correction")
	_, body, _ = registrar.post("/admin/students/corrections/bulk", url.Values{"do": {"reject"}, "reason": {"Not on the certificate"}, "id": {box(corr["Fon"], 1)}})
	contains(t, "bulk refuse corrections", body, "1 correction refused")
	if statusOf("record_corrections", corr["Tabi"]) != "needs_info" || statusOf("record_corrections", corr["Fon"]) != "rejected" {
		t.Fatal("ask and refuse")
	}

	// ---- status changes: the officer enters three; the Vice-Dean decides, the Registrar records
	on := time.Now().Format(time.DateOnly)
	for _, family := range []string{"Ngwa", "Tabi", "Fon"} {
		if st, _, to := officer.post("/admin/students/"+students[family].ID.String()+"/status-requests",
			url.Values{"kind": {"suspend"}, "reason": {"Misconduct"}, "effective": {on}}); st != 303 {
			t.Fatalf("request %s: %d %s", family, st, to)
		}
	}
	sr := map[string]uuid.UUID{}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for family, s := range students {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `select id from status_change_requests where tenant_id = $1 and student_id = $2`, tid, s.ID).Scan(&id); err != nil {
				return err
			}
			sr[family] = id
		}
		return nil
	})
	if _, body, _ := officer.get("/admin/students/status-requests"); strings.Contains(body, `id="requests-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatal("the officer gets the decisions bar")
	}
	st, body, _ = vdsr.get("/admin/students/status-requests?kind=suspend")
	mustStatus(t, "requests", st, 200, body)
	contains(t, "requests", body, `<form class="c-bulk" id="requests-bulk" method="post" action="/admin/students/status-requests/bulk"`,
		`value="`+box(sr["Ngwa"], 1)+`" form="requests-bulk"`, `name="back" value="/admin/students/status-requests?kind=suspend"`,
		`name="do" value="approve"`, `name="do" value="return"`, `name="do" value="reject"`)
	// the officer can't decide one
	_, body, _ = officer.post("/admin/students/status-requests/bulk", url.Values{"do": {"approve"}, "id": {box(sr["Ngwa"], 1)}})
	contains(t, "officer bulk", body, "1 couldn&#39;t be done", name("Ngwa"))
	if s := statusOf("status_change_requests", sr["Ngwa"]); s != "submitted" {
		t.Fatalf("the officer approved: %s", s)
	}
	back = "/admin/students/status-requests?kind=suspend"
	st, body, _ = vdsr.post("/admin/students/status-requests/bulk", url.Values{"do": {"approve"}, "back": {back},
		"id": {box(sr["Ngwa"], 1), box(sr["Tabi"], 7)}})
	mustStatus(t, "bulk approve", st, 200, body)
	contains(t, "bulk approve", body, "1 request approved", "1 couldn&#39;t be done", name("Tabi"), "It changed since")
	if statusOf("status_change_requests", sr["Ngwa"]) != "approved" || statusOf("status_change_requests", sr["Tabi"]) != "submitted" {
		t.Fatal("bulk approve: wrong rows changed")
	}
	_, body, _ = vdsr.post("/admin/students/status-requests/bulk", url.Values{"do": {"return"}, "back": {back}, "id": {box(sr["Tabi"], 1)}})
	contains(t, "return without a note", body, "Add a note: the requester reads it.", name("Tabi"))
	if statusOf("status_change_requests", sr["Tabi"]) != "submitted" {
		t.Fatal("returned without a note")
	}
	_, body, _ = vdsr.post("/admin/students/status-requests/bulk", url.Values{"do": {"return"}, "reason": {"Attach the report"}, "back": {back},
		"id": {box(sr["Tabi"], 1), box(sr["Fon"], 1)}})
	contains(t, "bulk return", body, "2 requests returned")
	if statusOf("status_change_requests", sr["Fon"]) != "returned" {
		t.Fatal("bulk return")
	}
	// recording: the Registrar on the Approved tab; the Vice-Dean gets no bar there
	if _, body, _ := vdsr.get("/admin/students/status-requests?status=approved"); strings.Contains(body, `id="requests-bulk"`) {
		t.Fatal("the Vice-Dean gets the record bar")
	}
	_, body, _ = registrar.get("/admin/students/status-requests?status=approved")
	contains(t, "to record", body, `value="`+box(sr["Ngwa"], 2)+`" form="requests-bulk"`, `name="do" value="record"`, "Record selected")
	_, body, _ = registrar.post("/admin/students/status-requests/bulk", url.Values{"do": {"record"}, "back": {"/admin/students/status-requests?status=approved"},
		"id": {box(sr["Ngwa"], 2)}})
	contains(t, "bulk record", body, "1 change recorded")
	if statusOf("status_change_requests", sr["Ngwa"]) != "recorded" || statusOf("students", students["Ngwa"].ID) != "suspended" {
		t.Fatal("bulk record")
	}
}
