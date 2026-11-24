//go:build integration

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/tenancy"
)

// upload posts a multipart form with one PNG file (the files module sniffs the content).
func (b browser) upload(path string, fields map[string]string, fileField string) (int, string, string) {
	b.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if fileField != "" {
		h := make(map[string][]string)
		h["Content-Disposition"] = []string{`form-data; name="` + fileField + `"; filename="proof.png"`}
		h["Content-Type"] = []string{"image/png"}
		w, err := mw.CreatePart(h)
		if err != nil {
			b.t.Fatal(err)
		}
		_, _ = w.Write(append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...))
	}
	_ = mw.Close()
	return b.send("POST", path, &body, mw.FormDataContentType(), true)
}

func must(t *testing.T, what string, ok bool, body string) {
	t.Helper()
	if !ok {
		t.Fatalf("%s: %s", what, body)
	}
}

func first(t *testing.T, re, body string) string {
	t.Helper()
	m := regexp.MustCompile(re).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no %s in %s", re, body)
	}
	return m[1]
}

// S-01 to S-05 and S-26 through the real router: the Requests tab and its checklist, the
// profile's contacts, a document upload, a correction with proof, a deferral taken back, then
// notifications and an announcement in the inbox, opened, read and muted.
func TestStudentRecordsAndInbox(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"stu1": "student"})
	faculty, dept, prog, year, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	studentID := seedID(slug, "student:stu1")
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		n := time.Now()
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{`update tenants set licensed_modules = '{M06,M28}', enabled_modules = '{M06,M28}' where id = $1`, []any{tid}},
			{`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
				values ($1,$2,'2026/27',$3,$4,'published',1,now())`, []any{year, tid, n.AddDate(0, -2, 0), n.AddDate(0, 8, 0)}},
			{`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
				($1,$3,'faculty','SC','Science','Sciences',null),($2,$3,'department','CSC','CS','Info',$1)`, []any{faculty, dept, tid}},
			{`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$2,0),($1,$3,$3,0),($1,$2,$3,1)`, []any{tid, faculty, dept}},
			{`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
				levels, total_credits, mode, status, activated_at) values
				($1,$2,$3,'BSC-CSC','Computer Science','Informatique','licence','BSc','Licence',3,180,'full_time','active',now())`, []any{prog, tid, dept}},
			{`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, []any{tid, seedID(slug, "user:stu1")}},
			{`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1,$2,$3,$4,'26SC0001',$5,$6,$7,200,'regular','active')`,
				[]any{studentID, tid, seedID(slug, "person:stu1"), uuid.New(), prog, uuid.New(), faculty}},
			{`insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at) values ($1,$2,$3,200,now())`,
				[]any{tid, studentID, year}},
			{`insert into document_requirements (id, tenant_id, code, name_en, name_fr, required, created_at, updated_at)
				values ($1,$2,'birth_certificate','Birth certificate','Acte de naissance',true,now(),now())`, []any{req, tid}},
		} {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	})
	stu := webSession(t, a, slug, "stu1")

	// The Requests tab: the checklist, the status and what may be asked for.
	st, body, _ := stu.get("/requests")
	must(t, "requests", st == 200 && strings.Contains(body, "Set up your student account") && strings.Contains(body, "1 required document to upload.") &&
		strings.Contains(body, `href="/requests/status?kind=defer"`) && strings.Contains(body, `href="/requests" aria-current="page"`), body)
	// a list that fits on one page has no pager; a page past the end shows the last
	st, body, _ = stu.get("/requests?req_page=4&cor_page=2")
	must(t, "requests paged", st == 200 && !strings.Contains(body, `class="c-pager"`), body)

	// S-02: contacts. A bad phone comes back with the field's message; a new phone is saved unverified.
	st, body, _ = stu.get("/profile")
	must(t, "profile", st == 200 && strings.Contains(body, "26SC0001") && strings.Contains(body, "Computer Science") &&
		strings.Contains(body, `href="/requests/correction?field=family_name"`), body)
	version := first(t, `name="version" value="(\d+)"`, body)
	contact := url.Values{"version": {version}, "phone": {"0670"}, "email": {"stu1@example.com"}, "emergencyName": {"Peter"}, "emergencyPhone": {"+237670000001"}}
	st, body, _ = stu.post("/profile/contact", contact)
	must(t, "bad phone", st == 422 && strings.Contains(body, "international format"), body)
	contact.Set("phone", "+237670000000")
	st, _, to := stu.post("/profile/contact", contact)
	must(t, "contact saved", st == 303 && to == "/profile?saved=phone", to)
	st, body, _ = stu.get("/profile?saved=phone")
	must(t, "unverified", st == 200 && strings.Contains(body, "saved unverified") && strings.Contains(body, "Not verified yet"), body)

	// S-03: the document goes through the files module, and waits for review.
	st, body, _ = stu.get("/documents")
	must(t, "documents", st == 200 && strings.Contains(body, `id="doc-birth_certificate"`) && strings.Contains(body, "To upload"), body)
	st, body, _ = stu.upload("/documents/"+req.String(), map[string]string{"_csrf": stu.csrf}, "")
	must(t, "no file", st == 422 && strings.Contains(body, "Choose a PDF, JPEG or PNG file"), body)
	st, _, to = stu.upload("/documents/"+req.String(), nil, "file")
	must(t, "upload", st == 303 && to == "/documents?sent=birth_certificate#doc-birth_certificate", to)
	st, body, _ = stu.get("/documents")
	must(t, "waiting", st == 200 && strings.Contains(body, "Waiting for review") && strings.Contains(body, "Replace"), body)

	// S-04: a correction with proof; the profile then shows the change asked for.
	st, body, _ = stu.get("/requests/correction?field=family_name")
	must(t, "correction form", st == 200 && strings.Contains(body, `value="family_name" selected`), body)
	st, body, _ = stu.upload("/requests/correction", map[string]string{"field": "family_name", "newValue": "Test"}, "proof")
	must(t, "same value", st == 422 && strings.Contains(body, "different from the one on your record"), body)
	st, _, to = stu.upload("/requests/correction", map[string]string{"field": "family_name", "newValue": "Achu", "reason": "Birth certificate"}, "proof")
	must(t, "correction", st == 303 && to == "/requests?sent=correction", to)
	if _, body, _ = stu.get("/profile"); !strings.Contains(body, "Change requested") || strings.Contains(body, "field=family_name") {
		t.Fatalf("pending correction: %s", body)
	}

	// S-05: a withdrawal needs the word typed; a deferral needs its return date, then is taken back.
	st, body, _ = stu.get("/requests/status?kind=withdraw")
	must(t, "withdraw form", st == 200 && strings.Contains(body, "Type WITHDRAW to confirm"), body)
	day := func(d int) string { return time.Now().AddDate(0, 0, d).Format(time.DateOnly) }
	st, body, _ = stu.upload("/requests/status", map[string]string{"kind": "withdraw", "reason": "Moving", "effectiveOn": day(7)}, "")
	must(t, "withdraw unconfirmed", st == 422 && strings.Contains(body, "Type the word exactly"), body)
	st, body, _ = stu.upload("/requests/status", map[string]string{"kind": "defer", "reason": "Illness", "effectiveOn": day(7)}, "")
	must(t, "defer without return date", st == 422 && strings.Contains(body, "return date"), body)
	if st, _, to := stu.get("/requests/status?kind=suspend"); st != 303 || to != "/requests" {
		t.Fatalf("a kind students can't ask for: %d %s", st, to)
	}
	st, _, to = stu.upload("/requests/status", map[string]string{"kind": "defer", "reason": "Illness", "effectiveOn": day(7), "untilOn": day(200)}, "evidence")
	must(t, "defer", st == 303 && to == "/requests?sent=status", to)
	st, body, _ = stu.get("/requests?sent=status")
	must(t, "deferral listed", st == 200 && strings.Contains(body, "Deferral") && strings.Contains(body, "Submitted") &&
		!strings.Contains(body, `href="/requests/status?kind=defer"`) && strings.Contains(body, "Family name"), body)
	cancel := first(t, `action="(/requests/status/[0-9a-f-]+/cancel)"`, body)
	st, _, to = stu.post(cancel, url.Values{"version": {"1"}})
	must(t, "cancel", st == 303 && to == "/requests?sent=cancelled", to)
	if _, body, _ = stu.get("/requests"); !strings.Contains(body, "Taken back") {
		t.Fatalf("cancelled: %s", body)
	}

	// S-26: a rejected document and a receipt notify the student; the registrar announces.
	tenant := tenantBySlug(t, a, slug)
	deliver := func(typ string, payload any) {
		b, _ := json.Marshal(payload)
		e := outbox.Envelope{ID: uuid.New(), TenantID: tenant.ID, Type: typ, AggregateID: uuid.New(), Seq: 1, Payload: b, OccurredAt: time.Now()}
		if err := a.Deliver(actor.With(tenancy.With(context.Background(), tenant), actor.System(actor.KindSystem)), e); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
	}
	receipt := uuid.New()
	deliver("finance.ReceiptIssued.v1", map[string]any{"paymentId": uuid.New(), "receiptId": receipt, "studentId": studentID, "receiptNumber": "RCT-2026-000007"})
	deliver("lifecycle.DocumentReviewed.v1", map[string]any{"studentId": studentID, "detail": "birth_certificate", "accepted": false})
	if st, b := as(t, a, slug, "registrar").Do("POST", "/v1/announcements", map[string]any{"audience": map[string]any{"type": "institution"},
		"titleEn": "Campus closed Friday", "bodyEn": "The campus is closed.\n\nClasses move online.", "titleFr": "Campus fermé vendredi", "bodyFr": "Fermé."}); st != 201 {
		t.Fatalf("announce: %d %v", st, b)
	}

	st, body, _ = stu.get("/")
	must(t, "badge on Home", st == 200 && strings.Contains(body, `class="x-inbox__badge" aria-hidden="true">3<`) && strings.Contains(body, `href="/inbox"`), body)
	st, body, _ = stu.get("/inbox")
	must(t, "inbox", st == 200 && strings.Contains(body, "Payment confirmed") && strings.Contains(body, "Document not accepted") &&
		strings.Contains(body, "Campus closed Friday") && strings.Contains(body, `name="to" value="/fees/receipts/`+receipt.String()+`"`), body)
	if _, body, _ := stu.get("/inbox?source=institution"); strings.Contains(body, "Payment confirmed") || !strings.Contains(body, "Campus closed Friday") {
		t.Fatalf("source filter: %s", body)
	}
	// the pager: offset pages over the service's cursor; the filters keep the page size and go to page 1
	must(t, "inbox pager", strings.Contains(body, `class="c-pager"`) && strings.Contains(body, " of ") &&
		strings.Contains(body, `class="c-pager__step c-pager__step--off" aria-disabled="true" aria-label="Next page"`), body)
	if _, body, _ := stu.get("/inbox?rows=50&page=2"); !strings.Contains(body, `href="/inbox?rows=50&amp;source=institution"`) ||
		!strings.Contains(body, "Payment confirmed") { // past the end: the last page
		t.Fatalf("inbox rows: %s", body)
	}
	docItem := ""
	for _, m := range regexp.MustCompile(`(?s)action="(/inbox/personal/[0-9a-f-]+/open)".*?name="to" value="([^"]*)"`).FindAllStringSubmatch(body, -1) {
		if m[2] == "/documents#doc-birth_certificate" {
			docItem = m[1]
		}
	}
	must(t, "the document's notification", docItem != "", body)
	st, _, to = stu.post(docItem, url.Values{"to": {"/documents#doc-birth_certificate"}})
	must(t, "open a notification", st == 303 && to == "/documents#doc-birth_certificate", to)
	if _, body, _ := stu.get("/inbox?unread=1"); strings.Contains(body, "Document not accepted") || !strings.Contains(body, "Payment confirmed") {
		t.Fatalf("unread only: %s", body)
	}
	ann := first(t, `action="(/inbox/announcement/[0-9a-f-]+/open)"`, body)
	st, _, to = stu.post(ann, url.Values{"to": {"https://elsewhere.example"}})
	must(t, "open the announcement", st == 303 && strings.HasPrefix(to, "/inbox/announcements/"), to)
	st, body, _ = stu.get(to)
	must(t, "announcement", st == 200 && strings.Contains(body, "Campus closed Friday") && strings.Contains(body, "Classes move online."), body)
	if st, _, _ := stu.get("/inbox/announcements/" + uuid.NewString()); st != 404 {
		t.Fatalf("unknown announcement: %d", st)
	}
	st, _, to = stu.post("/inbox/read-all", url.Values{"next": {"/inbox"}})
	must(t, "read all", st == 303 && to == "/inbox", to)
	if _, body, _ := stu.get("/inbox"); strings.Contains(body, "x-inbox__badge") || strings.Contains(body, "x-inbox__item--unread") {
		t.Fatalf("all read: %s", body)
	}

	// Mute university announcements: they leave the inbox; personal notifications stay.
	st, _, to = stu.post("/inbox/preferences", url.Values{"show_faculty": {"1"}, "show_department": {"1"}, "show_programme": {"1"}})
	must(t, "mute", st == 303 && to == "/inbox/preferences?saved=1", to)
	st, body, _ = stu.get("/inbox/preferences?saved=1")
	must(t, "preferences", st == 200 && strings.Contains(body, "Saved.") && !strings.Contains(body, `name="show_institution" value="1" aria-label="University" checked`), body)
	if _, body, _ := stu.get("/inbox"); strings.Contains(body, "Campus closed Friday") || !strings.Contains(body, "Payment confirmed") {
		t.Fatalf("muted: %s", body)
	}

	// Staff go on to their own Home.
	if st, _, to := webSession(t, a, slug, "registrar").get("/requests"); st != 303 || to != "/home" {
		t.Fatalf("staff: %d %s", st, to)
	}
}
