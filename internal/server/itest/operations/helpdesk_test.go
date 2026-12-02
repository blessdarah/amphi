//go:build integration

package operations

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server/servertest"
)

// M27 through the API: the system administrator sets up a faculty-scoped category tied to the
// registration gate; a CS student raises a request from it; only the Science faculty officer
// sees it (not the Arts one), picks it up, asks the student (the target pauses), the student
// answers, the officer resolves, the student reopens, then confirms. Notes never reach the
// student. Past its target, the Dean reassigns it; a reroute sends it to another category.
func TestHelpdeskAPI(t *testing.T) {
	a := servertest.Start(t)
	s := servertest.OperationsSchool(t, a)
	as := func(u string) caller { return servertest.As(t, a, s.Slug, u) }
	sys, fosc, foart, dean, stu1, stu2 := as("sysadmin"), as("fosc"), as("foart"), as("dean"), as("stu1"), as("stu2")

	reg := map[string]any{"nameEn": "Registration problems", "nameFr": "Problèmes d'inscription", "office": "faculty",
		"handlerRole": "faculty_officer", "headRole": "dean", "scope": "faculty", "targetDays": 3, "reopenDays": 7, "gate": "registration", "position": 1}
	st, b := fosc.Do("POST", "/v1/help-categories", reg)
	want(t, "officer configures", 403, st, b)
	st, cat := sys.Do("POST", "/v1/help-categories", reg)
	want(t, "add category", 201, st, cat)
	again := servertest.Clone(reg)
	again["nameEn"] = "Other registration"
	st, b = sys.Do("POST", "/v1/help-categories", again)
	want(t, "same gate twice", 409, st, b)
	bad := servertest.Clone(reg)
	bad["gate"], bad["handlerRole"] = "", "janitor"
	st, b = sys.Do("POST", "/v1/help-categories", bad)
	want(t, "unknown role", 422, st, b)
	letters := servertest.Clone(reg)
	letters["nameEn"], letters["nameFr"], letters["office"], letters["handlerRole"], letters["headRole"], letters["scope"], letters["gate"], letters["targetDays"] =
		"Letters", "Attestations", "registry", "registrar", "registrar", "institution", "", 5
	st, lettersCat := sys.Do("POST", "/v1/help-categories", letters)
	want(t, "letters", 201, st, lettersCat)

	st, b = stu1.Do("GET", "/v1/me/help-categories", nil)
	want(t, "student categories", 200, st, b)
	if len(items(b)) != 2 {
		t.Fatalf("categories %v", b)
	}
	st, b = fosc.Do("POST", "/v1/me/help-requests", map[string]any{"categoryId": str(cat, "id"), "subject": "x", "body": "y"})
	want(t, "staff don't raise", 403, st, b)
	st, req := stu1.Do("POST", "/v1/me/help-requests", map[string]any{"categoryId": str(cat, "id"), "subject": "I paid but registration says fee hold",
		"body": "Paid on 28 Nov, receipt RC-1.", "context": map[string]string{"gate": "registration", "reason": "hold.registration"}})
	want(t, "raise", 201, st, req)
	id := str(req, "id")
	if req["status"] != "open" || str(req, "reference") == "" {
		t.Fatalf("raised %v", req)
	}
	if n := count(t, a, s.Slug, `select count(*) from outbox_events where type = 'operations.RequestChanged.v1' and aggregate_id = $1`, uuid.MustParse(id)); n != 1 {
		t.Errorf("RequestChanged events: %d", n)
	}

	// Who sees it.
	st, b = foart.Do("GET", "/v1/help-requests", nil)
	want(t, "arts officer's queue", 200, st, b)
	if len(items(b)) != 0 {
		t.Errorf("arts officer sees %v", b)
	}
	st, b = foart.Do("GET", "/v1/help-requests/"+id, nil)
	want(t, "arts officer opens it", 404, st, b)
	st, b = stu2.Do("GET", "/v1/me/help-requests/"+id, nil)
	want(t, "another student", 404, st, b)
	st, b = fosc.Do("GET", "/v1/help-requests", nil)
	want(t, "science officer's queue", 200, st, b)
	if len(items(b)) != 1 || items(b)[0]["student"].(map[string]any)["matricule"] != "26OP0001" {
		t.Fatalf("science queue %v", b)
	}

	// Another office's backlog never crowds this one out: 2100 Arts requests with earlier targets.
	servertest.Owner(t, a, s.Slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into helpdesk_requests (id, tenant_id, reference, student_id, category_id, subject, faculty_id, department_id,
			status, raised_by, raised_at, target_at)
			select gen_random_uuid(), $1, 'HLP-2026-9' || lpad(n::text, 5, '0'), $2, $3, 'Backlog', $4, $5, 'open', $6, now(), now() + interval '1 day'
			from generate_series(1, 2100) n`, tid, s.Students["stu2"], uuid.MustParse(str(cat, "id")), s.Arts, s.History,
			servertest.SeedID(s.Slug, "user:stu2"))
		return err
	})
	st, b = fosc.Do("GET", "/v1/help-requests", nil)
	want(t, "science queue under an Arts backlog", 200, st, b)
	if len(items(b)) != 1 {
		t.Fatalf("science queue under backlog: %d items", len(items(b)))
	}

	// Pick up, note, ask: the target pauses.
	st, r := fosc.Do("POST", "/v1/help-requests/"+id+"/pick-up", map[string]any{"version": ver(req)})
	want(t, "pick up", 200, st, r)
	st, r = fosc.Do("POST", "/v1/help-requests/"+id+"/note", map[string]any{"version": ver(r), "body": "Check with bursary"})
	want(t, "note", 200, st, r)
	st, r = fosc.Do("POST", "/v1/help-requests/"+id+"/answer", map[string]any{"version": ver(r), "body": "Send the receipt photo?", "ask": true})
	want(t, "ask", 200, st, r)
	st, mine := stu1.Do("GET", "/v1/me/help-requests/"+id, nil)
	want(t, "student view", 200, st, mine)
	if mine["status"] != "waiting" {
		t.Errorf("waiting: %v", mine["status"])
	}
	for _, m := range mine["messages"].([]any) {
		if m.(map[string]any)["kind"] == "note" {
			t.Error("the student sees an internal note")
		}
	}
	st, r = stu1.Do("POST", "/v1/me/help-requests/"+id+"/reply", map[string]any{"version": ver(mine), "body": "Attached at the bursary."})
	want(t, "student answers", 200, st, r)
	if r["status"] != "in_progress" {
		t.Errorf("back in progress: %v", r["status"])
	}
	st, r = fosc.Do("GET", "/v1/help-requests/"+id, nil)
	want(t, "officer view", 200, st, r)
	st, r = fosc.Do("POST", "/v1/help-requests/"+id+"/answer", map[string]any{"version": ver(r), "body": "Hold lifted.", "resolve": true})
	want(t, "resolve", 200, st, r)
	st, mine = stu1.Do("GET", "/v1/me/help-requests/"+id, nil)
	want(t, "resolved", 200, st, mine)
	if mine["status"] != "resolved" || mine["reopensUntil"] == nil {
		t.Errorf("resolved %v", mine)
	}
	st, mine = stu1.Do("POST", "/v1/me/help-requests/"+id+"/reopen", map[string]any{"version": ver(mine), "body": "Still blocked"})
	want(t, "reopen", 200, st, mine)
	st, r = fosc.Do("GET", "/v1/help-requests/"+id, nil)
	want(t, "officer view 2", 200, st, r)
	st, r = fosc.Do("POST", "/v1/help-requests/"+id+"/resolve", map[string]any{"version": ver(r)})
	want(t, "resolve again", 200, st, r)
	st, mine = stu1.Do("GET", "/v1/me/help-requests/"+id, nil)
	want(t, "before confirm", 200, st, mine)
	st, mine = stu1.Do("POST", "/v1/me/help-requests/"+id+"/confirm", map[string]any{"version": ver(mine)})
	want(t, "confirm", 200, st, mine)
	if mine["status"] != "closed" {
		t.Errorf("closed: %v", mine["status"])
	}

	// A second request goes past its target: the Dean (head of the office) reassigns it.
	st, late := stu1.Do("POST", "/v1/me/help-requests", map[string]any{"categoryId": str(cat, "id"), "subject": "Course missing", "body": "CSC 301 isn't offered"})
	want(t, "raise 2", 201, st, late)
	lid := str(late, "id")
	servertest.Owner(t, a, s.Slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `update helpdesk_requests set raised_at = now() - interval '6 days', target_at = now() - interval '3 days' where id = $1`, lid)
		return err
	})
	st, b = dean.Do("GET", "/v1/help-requests?view=late", nil)
	want(t, "dean's late view", 200, st, b)
	if len(items(b)) != 1 || items(b)[0]["late"] != true {
		t.Fatalf("late %v", b)
	}
	st, r = fosc.Do("GET", "/v1/help-requests/"+lid, nil)
	want(t, "officer sees late", 200, st, r)
	st, b = fosc.Do("POST", "/v1/help-requests/"+lid+"/reassign", map[string]any{"version": ver(r), "ownerId": servertest.SeedID(s.Slug, "user:fosc").String()})
	want(t, "officer can't reassign", 403, st, b)
	st, b = dean.Do("POST", "/v1/help-requests/"+lid+"/reassign", map[string]any{"version": ver(r), "ownerId": servertest.SeedID(s.Slug, "user:foart").String()})
	want(t, "not a holder for this student", 422, st, b)
	st, r = dean.Do("POST", "/v1/help-requests/"+lid+"/reassign", map[string]any{"version": ver(r), "ownerId": servertest.SeedID(s.Slug, "user:fosc").String(),
		"note": "Please take this today"})
	want(t, "dean reassigns", 200, st, r)
	if str(r, "owner") == "" {
		t.Errorf("owner %v", r)
	}

	// Rerouted to Letters: the registrar has it now, with Letters' target.
	st, r = fosc.Do("POST", "/v1/help-requests/"+lid+"/reroute", map[string]any{"version": ver(r), "categoryId": str(lettersCat, "id")})
	want(t, "reroute", 200, st, r)
	st, b = as("registrar").Do("GET", "/v1/help-requests", nil)
	want(t, "registrar's queue", 200, st, b)
	if len(items(b)) != 1 || items(b)[0]["category"].(map[string]any)["nameEn"] != "Letters" {
		t.Errorf("registrar queue %v", b)
	}
	if n := count(t, a, s.Slug, `select count(*) from audit_log where action like 'helpdesk.%'`); n < 10 {
		t.Errorf("audit rows: %d", n)
	}

	// Archived: students can't choose it; withdraw works on a live request.
	st, c2 := sys.Do("GET", "/v1/help-categories/"+str(lettersCat, "id"), nil)
	want(t, "get category", 200, st, c2)
	st, _ = sys.Do("POST", "/v1/help-categories/"+str(lettersCat, "id")+"/archive", map[string]any{"version": ver(c2)})
	want(t, "archive", 200, st, nil)
	st, b = stu1.Do("POST", "/v1/me/help-requests", map[string]any{"categoryId": str(lettersCat, "id"), "subject": "x", "body": "y"})
	want(t, "raise in archived", 409, st, b)
	st, mine = stu1.Do("GET", "/v1/me/help-requests/"+lid, nil)
	want(t, "mine", 200, st, mine)
	st, mine = stu1.Do("POST", "/v1/me/help-requests/"+lid+"/withdraw", map[string]any{"version": ver(mine)})
	want(t, "withdraw", 200, st, mine)

	// A student has at most helpdesk.MaxLive requests live at once.
	for range 10 {
		st, b = stu1.Do("POST", "/v1/me/help-requests", map[string]any{"categoryId": str(cat, "id"), "subject": "Question", "body": "Help"})
		want(t, "raise within the cap", 201, st, b)
	}
	st, b = stu1.Do("POST", "/v1/me/help-requests", map[string]any{"categoryId": str(cat, "id"), "subject": "One more", "body": "Help"})
	want(t, "raise past the cap", 409, st, b)
	if b["code"] != "helpdesk.too_many_live" {
		t.Errorf("code %v", b["code"])
	}
}
