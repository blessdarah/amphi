//go:build integration

package web

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Students → Admissions (M05, Paper P3-12) at a live throwaway school: the officer creates and
// opens an intake through the wizard (with the core's errors on the way), the review queue lists,
// filters and takes a bulk shortlist with its report, the record page records the fee and
// verifies then rejects a document, a lecturer hears that applicant files hold personal data, the
// Dean reads without acting, and the pages render in French.
func TestWebAdmissionsIntake(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	licenceModules(t, slug, "M05")
	addPeople(t, a, slug, map[string]string{"adm": "admissions_officer", "lecturer": "", "dean": "",
		"app1": "", "app2": "", "app3": ""})
	faculty, dept, prog, prog2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		year := time.Now().Year()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`update tenants set status = 'active' where id = $1`, []any{tid}},
			{`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
				values ($1,$2,$3,$4,$5,'published',1,now())`, []any{uuid.New(), tid, fmt.Sprintf("%d/%02d", year, (year+1)%100),
				time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)}},
			{`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
				($1,$3,'faculty','SC','Science','Sciences',null),($2,$3,'department','CSC','CS','Info',$1)`, []any{faculty, dept, tid}},
			{`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$2,0),($1,$3,$3,0),($1,$2,$3,1)`, []any{tid, faculty, dept}},
			{`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
				levels, total_credits, mode, status, activated_at) values
				($1,$3,$4,'BSC-CSC','Computer Science','Informatique','licence','BSc','Licence',3,180,'full_time','active',now()),
				($2,$3,$4,'BSC-MAT','Mathematics','Mathématiques','licence','BSc','Licence',3,180,'full_time','active',now())`, []any{prog, prog2, tid, dept}},
			{`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
				values ($1,$2,$3,'dean','faculty',$4,'2026-01-01',$3)`, []any{uuid.New(), tid, seedID(slug, "user:dean"), faculty}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	sysadmin := as(t, a, slug, "sysadmin")
	if st, _ := sysadmin.Do("PUT", "/v1/institution/modules/M05", map[string]any{"enabled": true}); st >= 300 {
		if st, b := sysadmin.Do("POST", "/v1/institution/modules/M05/enable", map[string]any{}); st >= 300 {
			t.Fatalf("enable M05: %d %v", st, b)
		}
	}
	a.Tenants().Forget(tenantBySlug(t, a, slug).ID)
	adm, lecturer, dean := webSession(t, a, slug, "adm"), webSession(t, a, slug, "lecturer"), webSession(t, a, slug, "dean")
	ymd := func(days int) string { return time.Now().AddDate(0, 0, days).Format(time.DateOnly) }
	version := func(page string) string {
		m := regexp.MustCompile(`name="version" value="(\d+)"`).FindStringSubmatch(page)
		if m == nil {
			t.Fatal("no version on the page")
		}
		return m[1]
	}

	// No intake yet: the empty state offers to open one; the panel has Admissions.
	st, page, _ := adm.get("/admin/admissions")
	if st != 200 || !strings.Contains(page, "No intake yet") || !strings.Contains(page, `href="/admin/admissions/new"`) {
		t.Fatalf("empty state: %d", st)
	}
	_, page, _ = adm.get("/admin/admissions/new")
	year := regexp.MustCompile(`<option value="([0-9a-f-]{36})"`).FindStringSubmatch(page)
	if year == nil {
		t.Fatal("no academic year to pick")
	}
	code := "INT-" + strings.ToUpper(letters(6))
	dates := url.Values{"code": {code}, "nameEn": {"Main intake"}, "nameFr": {"Campagne principale"}, "year": {year[1]},
		"opensOn": {ymd(-1)}, "closesOn": {ymd(-2)}, "listDueOn": {ymd(40)}, "lettersBy": {ymd(45)}, "acceptBy": {ymd(60)},
		"maxChoices": {"2"}, "waitlistHours": {"72"}, "formFee": {"0"}, "acceptanceFee": {"0"}, "do": {"next"}}

	// Step 1: dates out of order come back on the field; then the draft is created.
	if st, page, _ := adm.post("/admin/admissions/new", dates); st != 422 || !strings.Contains(page, "Applications must close after they open") {
		t.Fatalf("dates out of order: %d", st)
	}
	dates.Set("closesOn", ymd(30))
	st, _, to := adm.post("/admin/admissions/new", dates)
	if st != 303 || !strings.HasSuffix(to, "/setup?step=2") {
		t.Fatalf("create: %d %s", st, to)
	}
	intake := strings.TrimSuffix(strings.TrimPrefix(to, "/admin/admissions/"), "/setup?step=2")
	base := "/admin/admissions/" + intake

	// Step 2: places must be a whole number (the row says so); then both programmes.
	_, page, _ = adm.get(base + "/setup?step=2")
	if !strings.Contains(page, "BSC-CSC") || !strings.Contains(page, "Form fields") || !strings.Contains(page, "Not available yet") {
		t.Fatal("step 2: programmes or stepper")
	}
	progs := url.Values{"step": {"2"}, "version": {version(page)}, "do": {"next"},
		prog.String() + ".on": {"1"}, prog.String() + ".route": {"on_file"}, prog.String() + ".places": {"two"},
		prog2.String() + ".on": {"1"}, prog2.String() + ".route": {"on_file"}, prog2.String() + ".places": {"1"}}
	if st, page, _ := adm.post(base+"/setup", progs); st != 422 || !strings.Contains(page, "Places must be a whole number") {
		t.Fatalf("bad places: %d", st)
	}
	progs.Set(prog.String()+".places", "2")
	if st, _, to := adm.post(base+"/setup", progs); st != 303 || !strings.HasSuffix(to, "step=3") {
		t.Fatalf("programmes: %d %s", st, to)
	}
	// Step 3: the fees; step 4: a document.
	_, page, _ = adm.get(base + "/setup?step=3")
	if st, _, to := adm.post(base+"/setup", url.Values{"step": {"3"}, "version": {version(page)}, "do": {"next"},
		"formFee": {"10000"}, "acceptanceFee": {"50000"}}); st != 303 || !strings.HasSuffix(to, "step=4") {
		t.Fatalf("fees: %d %s", st, to)
	}
	_, page, _ = adm.get(base + "/setup?step=4")
	if st, _, to := adm.post(base+"/setup", url.Values{"step": {"4"}, "version": {version(page)}, "do": {"next"},
		"d0.key": {"birth_certificate"}, "d0.en": {"Birth certificate"}, "d0.fr": {"Acte de naissance"}, "d0.required": {"1"},
		"d1.key": {""}, "d1.en": {""}, "d1.fr": {""}}); st != 303 || !strings.HasSuffix(to, "step=6") {
		t.Fatalf("documents: %d %s", st, to)
	}
	// Step 6: review, preview, open.
	_, page, _ = adm.get(base + "/setup?step=6")
	if !strings.Contains(page, "Open intake on") || !strings.Contains(page, "2 programmes · 3 places") || !strings.Contains(page, "Birth certificate") {
		t.Fatal("review step")
	}
	if st, page, _ := adm.get(base + "/preview?lang=fr"); st != 200 || !strings.Contains(page, "Acte de naissance") {
		t.Fatalf("preview: %d", st)
	}
	if st, _, to := adm.post(base+"/open", url.Values{"version": {version(page)}}); st != 303 || to != base+"?done=opened" {
		t.Fatalf("open: %d %s", st, to)
	}
	if _, page, _ := adm.get(base + "?done=opened"); !strings.Contains(page, "The intake is open.") || !strings.Contains(page, "Close intake") {
		t.Fatal("overview after opening")
	}

	// Three submitted applications (written directly: the applicant portal is another flow).
	ids := map[string]uuid.UUID{}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for n, x := range []struct {
			who, family, given, status string
			score                      any
			fee                        any
			doc                        string
			choice                     uuid.UUID
		}{
			{"app1", "Ngum", "Brenda", "in_vetting", 78.5, time.Now(), "verified", prog},
			{"app2", "Kevin", "Arnaud", "in_vetting", 70.0, time.Now(), "verified", prog},
			{"app3", "Ekane", "Ewane", "submitted", nil, nil, "uploaded", prog2},
		} {
			id := uuid.New()
			ids[x.who] = id
			if _, err := tx.Exec(ctx, `insert into applications (id, tenant_id, intake_id, number, person_id, user_id, status, family_name,
				given_names, email, exam, route, score, fee_ref, fee_paid_on, submitted_at)
				values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'{"kind":"gce","series":"A","subjects":[{"name":"Maths","grade":"B"}]}','on_file',$11,
				case when $12::date is null then '' else 'MOMO-1' end,$12,now())`,
				id, tid, intake, fmt.Sprintf("APP-%d-%05d", time.Now().Year(), n+1), seedID(slug, "person:"+x.who), seedID(slug, "user:"+x.who),
				x.status, x.family, x.given, x.who+"@example.com", x.score, x.fee); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into application_choices (tenant_id, application_id, rank, programme_id) values ($1,$2,1,$3)`, tid, id, x.choice); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into application_documents (tenant_id, application_id, key, file_id, status, uploaded_at)
				values ($1,$2,'birth_certificate',$3,$4,now())`, tid, id, uuid.New(), x.doc); err != nil {
				return err
			}
		}
		return nil
	})
	num := func(n int) string { return fmt.Sprintf("APP-%d-%05d", time.Now().Year(), n) }

	// The queue: tabs with counts, documents and score; filters and search.
	st, page, _ = adm.get(base + "/queue")
	if st != 200 || !strings.Contains(page, num(1)) || !strings.Contains(page, num(3)) || !strings.Contains(page, "78.5") ||
		!strings.Contains(page, "Fee due") || !strings.Contains(page, "3 applications match") {
		t.Fatalf("queue: %d", st)
	}
	if _, page, _ := adm.get(base + "/queue?programme=" + prog.String()); !strings.Contains(page, num(1)) || strings.Contains(page, num(3)) ||
		!strings.Contains(page, "2 places") {
		t.Fatal("programme filter")
	}
	if _, page, _ := adm.get(base + "/queue?q=Ewane"); strings.Contains(page, num(1)) || !strings.Contains(page, num(3)) {
		t.Fatal("search")
	}
	if _, page, _ := adm.get(base + "/queue?fee=no"); strings.Contains(page, num(2)) || !strings.Contains(page, num(3)) {
		t.Fatal("fee filter")
	}
	// The panel: Admissions and the review queue with its count.
	if !strings.Contains(page, `href="`+base+`/queue"`) || !strings.Contains(page, "Admission lists") {
		t.Fatal("panel entries")
	}

	// Bulk shortlist: two go through; the third has no fee recorded, and the report says so.
	st, page, _ = adm.post(base+"/queue/bulk", url.Values{"do": {"shortlist"}, "back": {base + "/queue"}, "programme_shortlist": {""},
		"id": {ids["app1"].String() + ":1", ids["app2"].String() + ":1", ids["app3"].String() + ":1"}})
	if st != 200 || !strings.Contains(page, "2 applications shortlisted") || !strings.Contains(page, "1 couldn&#39;t be decided") ||
		!strings.Contains(page, num(3)) || !strings.Contains(page, "Record the form fee first") {
		t.Fatalf("bulk: %d", st)
	}
	if _, page, _ := adm.get(base + "/queue?tab=shortlisted"); !strings.Contains(page, num(1)) || !strings.Contains(page, num(2)) {
		t.Fatal("shortlisted tab")
	}

	// The record: record the fee, verify the document, then ask for a clearer copy.
	rec := "/admin/admissions/applications/" + ids["app3"].String()
	if st, page, _ := adm.get(rec + "?tab=payments"); st != 200 || !strings.Contains(page, "Ewane Ekane") || !strings.Contains(page, "Record payment") {
		t.Fatalf("record: %d", st)
	}
	if st, page, _ := adm.post(rec+"/fee", url.Values{"version": {"1"}, "reference": {""}, "paidOn": {ymd(0)}}); st != 422 ||
		!strings.Contains(page, "Give the payment reference") {
		t.Fatalf("fee without reference: %d", st)
	}
	if st, _, to := adm.post(rec+"/fee", url.Values{"version": {"1"}, "reference": {"MOMO-778"}, "paidOn": {ymd(0)}}); st != 303 || !strings.Contains(to, "done=fee") {
		t.Fatalf("fee: %d %s", st, to)
	}
	if _, page, _ := adm.get(rec + "?tab=documents"); !strings.Contains(page, "/documents/birth_certificate/verify") {
		t.Fatal("no Verify")
	}
	if st, _, to := adm.post(rec+"/documents/birth_certificate/verify", url.Values{"version": {"2"}}); st != 303 || !strings.Contains(to, "done=verify") {
		t.Fatalf("verify: %d %s", st, to)
	}
	if st, page, _ := adm.post(rec+"/documents/birth_certificate/reject", url.Values{"version": {"3"}, "reason": {""}, "deadline": {ymd(7)}}); st != 422 ||
		!strings.Contains(page, "Give a reason") {
		t.Fatalf("reject without reason: %d", st)
	}
	if st, _, to := adm.post(rec+"/documents/birth_certificate/reject", url.Values{"version": {"3"}, "reason": {"Blurred"}, "deadline": {ymd(7)}}); st != 303 ||
		!strings.Contains(to, "done=reject") {
		t.Fatalf("reject: %d %s", st, to)
	}
	if _, page, _ := adm.get(rec); !strings.Contains(page, "Waiting on applicant") {
		t.Fatal("needs info after reject")
	}
	if _, page, _ := adm.get(rec + "?tab=history"); !strings.Contains(page, "Document reviewed") || !strings.Contains(page, "Form fee recorded") {
		t.Fatal("history")
	}

	// A lecturer hears that applicant files hold personal data; the Dean reads, view only.
	for _, path := range []string{"/admin/admissions", base + "/queue", rec} {
		if st, page, _ := lecturer.get(path); st != 403 || !strings.Contains(page, "Admissions is for the admissions team") {
			t.Fatalf("lecturer %s: %d", path, st)
		}
	}
	if st, page, _ := dean.get(base + "/queue"); st != 200 || !strings.Contains(page, "View only") || strings.Contains(page, "queue-bulk") {
		t.Fatalf("dean queue: %d", st)
	}
	if _, page, _ := dean.get("/admin/admissions"); !strings.Contains(page, base+"/lists/"+faculty.String()) {
		t.Fatal("the Dean can't reach the faculty list")
	}

	// French.
	if st, _, _ := adm.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/"}}); st != 303 {
		t.Fatalf("language: %d", st)
	}
	if _, page, _ := adm.get(base + "/queue"); !strings.Contains(page, `lang="fr"`) || !strings.Contains(page, "File d&#39;examen") ||
		!strings.Contains(page, "À examiner") {
		t.Fatal("queue in French")
	}
}
