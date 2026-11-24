//go:build integration

package lifecycle

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// M05 admissions end to end (LLD M05): intake → sign-up → application → vetting → the Dean's
// list → letters → offer → acceptance fee → M06's ready list → matriculation on the same account.

type admSchool struct {
	school
	faculty, year          string
	adm, dean, deanOfficer servertest.Caller
	lecturer               servertest.Caller
	public                 servertest.Caller
}

func admSetup(t *testing.T) admSchool {
	t.Helper()
	s := setup(t)
	servertest.LicenceModules(t, s.slug, "M05", "M06")
	servertest.AddPeople(t, s.a, s.slug, map[string]string{"adm": "admissions_officer", "lecturer": "", "deanofficer": "admissions_officer", "dean": ""})
	var faculty, year uuid.UUID
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		if err := tx.QueryRow(ctx, `select id from org_units where tenant_id = $1 and code = 'SC'`, tid).Scan(&faculty); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select id from academic_years where tenant_id = $1`, tid).Scan(&year); err != nil {
			return err
		}
		for _, who := range []string{"dean", "deanofficer"} {
			if _, err := tx.Exec(ctx, `insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
				values ($1, $2, $3, 'dean', 'faculty', $4, '2026-01-01', $3)`, uuid.New(), tid, servertest.SeedID(s.slug, "user:"+who), faculty); err != nil {
				return err
			}
		}
		return nil
	})
	sysadmin := servertest.As(t, s.a, s.slug, "sysadmin")
	if st, _ := sysadmin.Do("PUT", "/v1/institution/modules/M05", map[string]any{"enabled": true}); st >= 300 {
		if st, b := sysadmin.Do("POST", "/v1/institution/modules/M05/enable", map[string]any{}); st >= 300 {
			t.Fatalf("enable M05: %d %v", st, b)
		}
	}
	s.a.Tenants().Forget(servertest.TenantBySlug(t, s.a, s.slug).ID)
	return admSchool{school: s, faculty: faculty.String(), year: year.String(),
		adm: servertest.As(t, s.a, s.slug, "adm"), dean: servertest.As(t, s.a, s.slug, "dean"), deanOfficer: servertest.As(t, s.a, s.slug, "deanofficer"),
		lecturer: servertest.As(t, s.a, s.slug, "lecturer"), public: servertest.Caller{T: t, A: s.a, Host: s.slug + ".localhost"}}
}

func ymd(days int) string { return time.Now().AddDate(0, 0, days).Format(time.DateOnly) }

// intake creates and opens an intake: the two programmes (2 places and 1), on file, a birth certificate.
func (s admSchool) intake(t *testing.T, formFee int) map[string]any {
	t.Helper()
	st, in := s.adm.Do("POST", "/v1/admissions/intakes", map[string]any{"code": "INT-" + servertest.Letters(6), "nameEn": "Main intake",
		"nameFr": "Campagne principale", "academicYearId": s.year, "opensOn": ymd(-1), "closesOn": ymd(30), "listDueOn": ymd(40),
		"lettersBy": ymd(45), "acceptBy": ymd(60), "formFee": formFee, "acceptanceFee": 50000})
	expect(t, "create intake", 201, st, in)
	id := in["id"].(string)
	st, in = s.adm.Do("PUT", "/v1/admissions/intakes/"+id+"/programmes", map[string]any{"version": version(in), "programmes": []map[string]any{
		{"programmeId": s.programme, "places": 2, "route": "on_file"}, {"programmeId": s.other, "places": 1, "route": "on_file"}}})
	expect(t, "programmes", 200, st, in)
	st, in = s.adm.Do("PUT", "/v1/admissions/intakes/"+id+"/documents", map[string]any{"version": version(in), "documents": []map[string]any{
		{"key": "birth_certificate", "labelEn": "Birth certificate", "labelFr": "Acte de naissance", "required": true}}})
	expect(t, "documents", 200, st, in)
	st, in = s.adm.Do("POST", "/v1/admissions/intakes/"+id+"/open", map[string]any{"version": version(in)})
	expect(t, "open", 200, st, in)
	return in
}

// signUp creates an applicant account through the public endpoint and signs in as them.
func (s admSchool) signUp(t *testing.T, given string) servertest.Caller {
	t.Helper()
	email := strings.ToLower(given) + "." + strings.ToLower(servertest.Letters(5)) + "@example.com"
	st, b := s.public.Do("POST", "/v1/applicants", map[string]any{"familyName": "Ngwa", "givenNames": given, "email": email, "locale": "en"})
	expect(t, "sign up", 201, st, b)
	if b["inviteSent"] != true {
		t.Fatalf("invite: %v", b)
	}
	return servertest.Caller{T: t, A: s.a, Host: s.slug + ".localhost", Token: s.idp.subject(email)}
}

// apply starts, fills, uploads and submits an application; it returns the application.
func (s admSchool) apply(t *testing.T, who servertest.Caller, intake string, choices ...string) map[string]any {
	t.Helper()
	st, app := who.Do("POST", "/v1/me/applications", map[string]any{"intakeId": intake})
	expect(t, "start", 201, st, app)
	id := app["id"].(string)
	st, app = who.Do("PATCH", "/v1/me/applications/"+id, map[string]any{"version": version(app),
		"personal": map[string]any{"familyName": "Ngwa", "givenNames": "Test", "dateOfBirth": "2007-03-14", "sex": "female",
			"nationality": "Cameroonian", "email": app["personal"].(map[string]any)["email"], "phone": "+237670000001"},
		"choices": choices, "exam": map[string]any{"kind": "gce", "series": "A", "session": "2026", "subjects": []map[string]any{{"name": "Maths", "grade": "A"}}}})
	expect(t, "fill", 200, st, app)
	file := s.upload(t, who)
	st, app = who.Do("PUT", "/v1/me/applications/"+id+"/documents/birth_certificate", map[string]any{"version": version(app), "fileId": file})
	expect(t, "attach", 200, st, app)
	st, app = who.Do("POST", "/v1/me/applications/"+id+"/submit", map[string]any{"version": version(app)})
	expect(t, "submit", 200, st, app)
	return app
}

// vet records the fee, verifies the document, scores and decides.
func (s admSchool) vet(t *testing.T, id string, score float64, outcome string, programme *string) map[string]any {
	t.Helper()
	st, app := s.adm.Do("GET", "/v1/admissions/applications/"+id, nil)
	expect(t, "get", 200, st, app)
	if app["status"] == "submitted" {
		st, app = s.adm.Do("POST", "/v1/admissions/applications/"+id+"/fee", map[string]any{"version": version(app), "reference": "MOMO-" + servertest.Letters(6), "paidOn": ymd(0)})
		expect(t, "fee", 200, st, app)
	}
	st, app = s.adm.Do("POST", "/v1/admissions/applications/"+id+"/documents/birth_certificate/verify", map[string]any{"version": version(app)})
	expect(t, "verify", 200, st, app)
	st, app = s.adm.Do("POST", "/v1/admissions/applications/"+id+"/score", map[string]any{"version": version(app), "score": score})
	expect(t, "score", 200, st, app)
	body := map[string]any{"version": version(app), "outcome": outcome}
	if programme != nil {
		body["programmeId"] = *programme
	}
	if outcome == "not_admit" {
		body["reason"] = "below the cut-off"
	}
	st, app = s.adm.Do("POST", "/v1/admissions/applications/"+id+"/decision", body)
	expect(t, "decide", 200, st, app)
	return app
}

func (s admSchool) approveList(t *testing.T, intake string) {
	t.Helper()
	st, l := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/send", nil)
	expect(t, "send list", 200, st, l)
	st, l = s.dean.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/approve", map[string]any{"version": version(l)})
	expect(t, "approve list", 200, st, l)
	st, b := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/letters", nil)
	expect(t, "letters", 200, st, b)
}

func (s admSchool) tenantCtx(t *testing.T) context.Context {
	return actor.With(tenancy.With(context.Background(), servertest.TenantBySlug(t, s.a, s.slug)), actor.System(actor.KindSystem))
}

// deliver runs the events of a type so far through their subscribers, as the worker would.
func (s admSchool) deliver(t *testing.T, typ string) {
	t.Helper()
	ctx := s.tenantCtx(t)
	var events []outbox.Envelope
	err := s.a.DB().ReadTx(ctx, func(ctx context.Context) error {
		tn, _ := tenancy.From(ctx)
		rows, err := servertest.Query(ctx, `select id, tenant_id, type, aggregate_id, aggregate_seq, payload, occurred_at
			from outbox_events where tenant_id = $1 and type = $2 order by occurred_at, aggregate_seq`, tn.ID, typ)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (outbox.Envelope, error) {
			var e outbox.Envelope
			return e, row.Scan(&e.ID, &e.TenantID, &e.Type, &e.AggregateID, &e.Seq, &e.Payload, &e.OccurredAt)
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if err := s.a.Deliver(ctx, e); err != nil {
			t.Fatalf("deliver %s: %v", e.Type, err)
		}
	}
}

func firstOffer(t *testing.T, who servertest.Caller, app string) map[string]any {
	t.Helper()
	st, mine := who.Do("GET", "/v1/me/applications/"+app, nil)
	expect(t, "mine", 200, st, mine)
	offers, _ := mine["offers"].([]any)
	if len(offers) == 0 {
		t.Fatalf("no offer: %v", mine)
	}
	return offers[len(offers)-1].(map[string]any)
}

func TestAdmissionsEndToEnd(t *testing.T) {
	s := admSetup(t)
	in := s.intake(t, 10000)
	intake := in["id"].(string)

	// Public: the open intake is listed without signing in.
	st, open := s.public.Do("GET", "/v1/admissions/open", nil)
	expect(t, "open intakes", 200, st, open)
	if !strings.Contains(fmt.Sprint(open["items"]), intake) {
		t.Fatalf("open intakes: %v", open)
	}

	// Sign-up: an account, a login with an invite; the same email can't sign up twice.
	logins := len(s.idp.logins)
	brenda := s.signUp(t, "Brenda")
	if len(s.idp.logins) != logins+1 {
		t.Fatalf("logins: %d", len(s.idp.logins))
	}
	st, me := brenda.Do("GET", "/v1/me/applicant", nil)
	expect(t, "me", 200, st, me)
	st, b := s.public.Do("POST", "/v1/applicants", map[string]any{"familyName": "X", "givenNames": "Y", "email": me["email"]})
	if st != 409 || b["code"] != "admission.email_taken" {
		t.Fatalf("second sign-up: %d %v", st, b)
	}

	app := s.apply(t, brenda, intake, s.programme, s.other)
	id := app["id"].(string)
	if app["status"] != "submitted" || !strings.HasPrefix(app["number"].(string), "APP-") {
		t.Fatalf("submitted: %v", app)
	}
	// One application per person per intake.
	st, b = brenda.Do("POST", "/v1/me/applications", map[string]any{"intakeId": intake})
	if st != 409 || b["code"] != "admission.already_applied" {
		t.Fatalf("second application: %d %v", st, b)
	}

	// Who reads applicant files: the officer and the faculty's Dean; a lecturer hears they hold personal data.
	st, q := s.adm.Do("GET", "/v1/admissions/intakes/"+intake+"/applications", nil)
	expect(t, "queue", 200, st, q)
	if len(q["items"].([]any)) != 1 {
		t.Fatalf("queue: %v", q)
	}
	if st, b := s.lecturer.Do("GET", "/v1/admissions/applications/"+id, nil); st != 403 || b["code"] != "admission.personal_data" {
		t.Fatalf("lecturer reads a file: %d %v", st, b)
	}
	if st, b := s.lecturer.Do("GET", "/v1/admissions/intakes/"+intake+"/applications", nil); st != 403 {
		t.Fatalf("lecturer reads the queue: %d %v", st, b)
	}
	if st, b := s.dean.Do("GET", "/v1/admissions/applications/"+id, nil); st != 200 {
		t.Fatalf("Dean reads a file in the faculty: %d %v", st, b)
	}
	if st, b := s.dean.Do("POST", "/v1/admissions/applications/"+id+"/score", map[string]any{"version": version(app), "score": 12}); st != 403 {
		t.Fatalf("Dean vets: %d %v", st, b)
	}

	// Sending waits on every decision.
	if st, b := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/send", nil); st != 409 || b["code"] != "admission.list_not_ready" {
		t.Fatalf("send too early: %d %v", st, b)
	}
	s.vet(t, id, 15.5, "shortlist", nil)

	// The list: the officer sends it; neither they nor someone who sent it may approve; the Dean does.
	st, l := s.deanOfficer.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/send", nil)
	expect(t, "send", 200, st, l)
	if st, b := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/approve", map[string]any{"version": version(l)}); st != 403 {
		t.Fatalf("officer approves: %d %v", st, b)
	}
	if st, b := s.deanOfficer.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/approve", map[string]any{"version": version(l)}); st != 403 || b["code"] != "admission.own_list" {
		t.Fatalf("sender approves: %d %v", st, b)
	}
	if st, b := s.lecturer.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/approve", map[string]any{"version": version(l)}); st != 403 {
		t.Fatalf("lecturer approves: %d %v", st, b)
	}
	// While the list is with the Dean, decisions are frozen.
	st, cur := s.adm.Do("GET", "/v1/admissions/applications/"+id, nil)
	expect(t, "get", 200, st, cur)
	if st, b := s.adm.Do("POST", "/v1/admissions/applications/"+id+"/reopen", map[string]any{"version": version(cur)}); st != 409 || b["code"] != "admission.list_frozen" {
		t.Fatalf("reopen while pending: %d %v", st, b)
	}
	// Returned, then sent again (v2) and approved.
	st, l = s.dean.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/return", map[string]any{"version": version(l), "comment": "Check the cut-off"})
	expect(t, "return", 200, st, l)
	st, l = s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/send", nil)
	expect(t, "send again", 200, st, l)
	if l["round"].(float64) != 2 {
		t.Fatalf("round: %v", l)
	}
	st, l = s.dean.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+s.faculty+"/approve", map[string]any{"version": version(l), "comment": "Approved"})
	expect(t, "approve", 200, st, l)
	st, lists := s.dean.Do("GET", "/v1/admissions/intakes/"+intake+"/lists", nil)
	expect(t, "lists", 200, st, lists)
	fl := lists["items"].([]any)[0].(map[string]any)
	if fl["status"] != "approved" || fl["admit"].(float64) != 1 || fl["unfilled"].(float64) != 2 {
		t.Fatalf("faculty list: %v", fl)
	}

	// Letters: an offer; the applicant accepts.
	st, letters := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/letters", nil)
	expect(t, "letters", 200, st, letters)
	if len(letters["offers"].([]any)) != 1 {
		t.Fatalf("letters: %v", letters)
	}
	if st, b := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/letters", nil); st != 409 {
		t.Fatalf("letters twice: %d %v", st, b)
	}
	offer := firstOffer(t, brenda, id)
	if offer["status"] != "made" || offer["kind"] != "list" {
		t.Fatalf("offer: %v", offer)
	}
	st, offer = brenda.Do("POST", "/v1/me/offers/"+offer["id"].(string)+"/accept", map[string]any{"version": version(offer)})
	expect(t, "accept", 200, st, offer)

	// The acceptance fee hands Brenda to M06's ready list, on her own person.
	st, offer = s.adm.Do("POST", "/v1/admissions/offers/"+offer["id"].(string)+"/acceptance-fee", map[string]any{"version": version(offer), "reference": "BANK-778", "paidOn": ymd(0)})
	expect(t, "acceptance fee", 200, st, offer)
	if offer["status"] != "paid" {
		t.Fatalf("paid: %v", offer)
	}
	s.deliver(t, "admissions.AdmissionFeeConfirmed.v1")
	s.deliver(t, "admissions.AdmissionFeeConfirmed.v1") // twice: still one candidate
	st, ready := s.registrar.Do("GET", "/v1/matriculation/candidates?status=ready", nil)
	expect(t, "ready list", 200, st, ready)
	items := ready["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("ready list: %v", ready)
	}
	c := items[0].(map[string]any)
	if c["id"] != id || c["personId"] != me["personId"] || c["reference"] != app["number"] {
		t.Fatalf("candidate: %v (applicant %v)", c, me)
	}

	// Matriculation reuses the applicant's person, user and login: no new login, no invite.
	logins = len(s.idp.logins)
	st, batch := s.registrar.Do("POST", "/v1/matriculation/batches", map[string]any{"candidateIds": []string{id}})
	expect(t, "batch", 200, st, batch)
	it := batch["items"].([]any)[0].(map[string]any)
	if it["outcome"] != "matriculated" || it["inviteSent"] != false {
		t.Fatalf("batch: %v", it)
	}
	if len(s.idp.logins) != logins {
		t.Fatalf("a new login was created: %d → %d", logins, len(s.idp.logins))
	}
	st, rec := brenda.Do("GET", "/v1/me/student", nil)
	expect(t, "Brenda signs in as a student with her applicant login", 200, st, rec)
	if rec["matricule"] != it["matricule"] || rec["dateOfBirth"] != "2007-03-14" {
		t.Fatalf("record: %v", rec)
	}
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		var users int
		if err := tx.QueryRow(ctx, `select count(*) from users where tenant_id = $1 and person_id = $2`, tid, me["personId"]).Scan(&users); err != nil {
			return err
		}
		if users != 1 {
			t.Errorf("users for the person: %d", users)
		}
		var events int
		if err := tx.QueryRow(ctx, `select count(*) from outbox_events where tenant_id = $1 and type like 'admissions.%'`, tid).Scan(&events); err != nil {
			return err
		}
		var audits int
		if err := tx.QueryRow(ctx, `select count(*) from audit_log where tenant_id = $1 and action like 'admission.%'`, tid).Scan(&audits); err != nil {
			return err
		}
		if events < 8 || audits < 10 {
			t.Errorf("events %d, audit rows %d", events, audits)
		}
		return nil
	})

	// Another school sees nothing of this one (RLS).
	if st, b := servertest.As(t, s.a, "uba", "superadmin").Do("GET", "/v1/admissions/applications/"+id, nil); st != 404 {
		t.Fatalf("another school reads the application: %d %v", st, b)
	}
}

func TestAdmissionsWaitlistAfterDecline(t *testing.T) {
	s := admSetup(t)
	intake := s.intake(t, 10000)["id"].(string)
	first, second := s.signUp(t, "First"), s.signUp(t, "Second")
	a1 := s.apply(t, first, intake, s.other)["id"].(string)
	a2 := s.apply(t, second, intake, s.other)["id"].(string)
	s.vet(t, a1, 16, "shortlist", nil)
	// The programme has one place: a second shortlist is refused, the waitlist isn't.
	cur := s.vet(t, a2, 13, "waitlist", nil)
	if st, b := s.adm.Do("POST", "/v1/admissions/applications/"+a2+"/decision", map[string]any{"version": version(cur), "outcome": "shortlist"}); st != 409 || b["code"] != "admission.no_places" {
		t.Fatalf("shortlist past the places: %d %v", st, b)
	}
	if st, b := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/waitlist-offers", map[string]any{"programmeId": s.other}); st != 409 {
		t.Fatalf("waitlist offer before the list: %d %v", st, b)
	}
	s.approveList(t, intake)
	if st, b := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/waitlist-offers", map[string]any{"programmeId": s.other}); st != 409 || b["code"] != "admission.no_places" {
		t.Fatalf("waitlist offer with no free place: %d %v", st, b)
	}
	offer := firstOffer(t, first, a1)
	st, offer := first.Do("POST", "/v1/me/offers/"+offer["id"].(string)+"/decline", map[string]any{"version": version(offer)})
	expect(t, "decline", 200, st, offer)
	st, made := s.adm.Do("POST", "/v1/admissions/intakes/"+intake+"/waitlist-offers", map[string]any{"programmeId": s.other})
	expect(t, "waitlist offer", 200, st, made)
	if len(made["items"].([]any)) != 1 {
		t.Fatalf("waitlist offers: %v", made)
	}
	w := firstOffer(t, second, a2)
	if w["kind"] != "waitlist" || w["status"] != "made" {
		t.Fatalf("waitlist offer: %v", w)
	}
	deadline, _ := time.Parse(time.RFC3339, w["deadline"].(string))
	if d := time.Until(deadline); d < 71*time.Hour || d > 73*time.Hour {
		t.Fatalf("72 hours: %v", d)
	}
	st, board := s.adm.Do("GET", "/v1/admissions/intakes/"+intake+"/offers", nil)
	expect(t, "board", 200, st, board)
	for _, x := range board["board"].([]any) {
		b := x.(map[string]any)
		if b["programmeId"] == s.other && (b["declined"].(float64) != 1 || b["free"].(float64) != 0 || b["offered"].(float64) != 2) {
			t.Fatalf("board: %v", b)
		}
	}
}

func TestAdmissionsJobs(t *testing.T) {
	s := admSetup(t)
	intake := s.intake(t, 0) // no form fee: submitted applications go straight to vetting
	iid := intake["id"].(string)
	lapser, slow := s.signUp(t, "Lapser"), s.signUp(t, "Slow")
	a1 := s.apply(t, lapser, iid, s.programme)
	if a1["status"] != "in_vetting" {
		t.Fatalf("free form: %v", a1)
	}
	a2 := s.apply(t, slow, iid, s.programme)
	s.vet(t, a1["id"].(string), 14, "shortlist", nil)

	// Needs info: the officer rejects the document; the applicant re-uploads; it's back in vetting.
	id2 := a2["id"].(string)
	st, cur := s.adm.Do("POST", "/v1/admissions/applications/"+id2+"/documents/birth_certificate/reject",
		map[string]any{"version": version(a2), "reason": "Blurred", "deadline": time.Now().Add(48 * time.Hour).Format(time.RFC3339)})
	expect(t, "reject", 200, st, cur)
	if cur["status"] != "needs_info" {
		t.Fatalf("needs info: %v", cur)
	}
	st, mine := slow.Do("GET", "/v1/me/applications/"+id2, nil)
	expect(t, "mine", 200, st, mine)
	file := s.upload(t, slow)
	st, mine = slow.Do("PUT", "/v1/me/applications/"+id2+"/documents/birth_certificate", map[string]any{"version": version(mine), "fileId": file})
	expect(t, "re-upload", 200, st, mine)
	if mine["status"] != "in_vetting" {
		t.Fatalf("back in vetting: %v", mine)
	}
	// Rejected again, and the deadline passes: the job doesn't admit it.
	st, cur = s.adm.Do("POST", "/v1/admissions/applications/"+id2+"/documents/birth_certificate/reject",
		map[string]any{"version": version(mine), "reason": "Still blurred", "deadline": time.Now().Add(time.Hour).Format(time.RFC3339)})
	expect(t, "reject again", 200, st, cur)
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update applications set info_deadline = now() - interval '1 minute' where tenant_id = $1 and id = $2`, tid, id2)
		return err
	})
	if r := s.a.Admissions().RunJobsIn(tenancy.With(context.Background(), servertest.TenantBySlug(t, s.a, s.slug))); r.Expired != 1 {
		t.Fatalf("expire: %+v", r)
	}
	st, cur = s.adm.Do("GET", "/v1/admissions/applications/"+id2, nil)
	expect(t, "expired", 200, st, cur)
	if cur["status"] != "not_admitted" || cur["decisionReason"] != "documents" {
		t.Fatalf("expired: %v", cur)
	}

	// An offer not answered by its deadline lapses, and frees its place.
	s.approveList(t, iid)
	offer := firstOffer(t, lapser, a1["id"].(string))
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update admission_offers set deadline = now() - interval '1 minute' where tenant_id = $1 and id = $2`, tid, offer["id"])
		return err
	})
	if st, b := lapser.Do("POST", "/v1/me/offers/"+offer["id"].(string)+"/accept", map[string]any{"version": version(offer)}); st != 409 || b["code"] != "admission.offer_expired" {
		t.Fatalf("accept late: %d %v", st, b)
	}
	// The intake closes once its closing day has passed.
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update admission_intakes set opens_on = current_date - 10, closes_on = current_date - 1 where tenant_id = $1 and id = $2`, tid, iid)
		return err
	})
	r := s.a.Admissions().RunJobsIn(tenancy.With(context.Background(), servertest.TenantBySlug(t, s.a, s.slug)))
	if r.Lapsed != 1 || r.Closed != 1 {
		t.Fatalf("jobs: %+v", r)
	}
	if again := s.a.Admissions().RunJobsIn(tenancy.With(context.Background(), servertest.TenantBySlug(t, s.a, s.slug))); again.Closed+again.Lapsed+again.Expired != 0 {
		t.Fatalf("second run changed something: %+v", again)
	}
	offer = firstOffer(t, lapser, a1["id"].(string))
	if offer["status"] != "lapsed" {
		t.Fatalf("lapsed: %v", offer)
	}
	st, in := s.adm.Do("GET", "/v1/admissions/intakes/"+iid, nil)
	expect(t, "intake", 200, st, in)
	if in["status"] != "closed" {
		t.Fatalf("closed: %v", in)
	}
	// Notifications reach the applicant (needs info, letter, lapse).
	for _, typ := range []string{"admissions.ApplicationNeedsInfo.v1", "admissions.DecisionLetterSent.v1", "admissions.OfferLapsed.v1"} {
		s.deliver(t, typ)
	}
	_, me := slow.Do("GET", "/v1/me/applicant", nil)
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		var kinds []string
		rows, err := tx.Query(ctx, `select kind from notifications where tenant_id = $1 and person_id = $2 order by kind`, tid, me["personId"])
		if err != nil {
			return err
		}
		if kinds, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if !strings.Contains(strings.Join(kinds, ","), "admission_needs_info") || !strings.Contains(strings.Join(kinds, ","), "admission_not_admitted") {
			t.Errorf("notifications: %v", kinds)
		}
		return nil
	})
}

func TestAdmissionsSwitchedOff(t *testing.T) {
	s := setup(t) // M06 only
	if st, b := servertest.As(t, s.a, s.slug, "registrar").Do("GET", "/v1/admissions/intakes", nil); st != 403 || b["code"] != "module.disabled" {
		t.Fatalf("admissions off: %d %v", st, b)
	}
	if st, b := (servertest.Caller{T: t, A: s.a, Host: s.slug + ".localhost"}).Do("GET", "/v1/admissions/open", nil); st != 403 || b["code"] != "module.disabled" {
		t.Fatalf("public admissions off: %d %v", st, b)
	}
}
