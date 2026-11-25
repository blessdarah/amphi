//go:build integration

package web

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/staff"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// M05 Admissions, part 2 in the web app (Paper P3-12, P3b-27): the officer sends a faculty's
// list (blocked while an application is undecided); the sender can't approve it, an officer
// without the Dean's role can't either, returning needs a comment; the Dean approves it; the
// letters go and make the offers; an accepted offer's acceptance fee is recorded and the person
// shows on the matriculation ready list; a declined offer releases a place the waitlist gets;
// the Dean's page in French.
func TestWebAdmissionLists(t *testing.T) {
	s := admissionsSchool(t)
	adm, dean, deanOfficer, registrar := webSession(t, s.a, s.slug, "adm"), webSession(t, s.a, s.slug, "dean"),
		webSession(t, s.a, s.slug, "deanofficer"), webSession(t, s.a, s.slug, "registrar")
	intake := s.intake(t)
	base := "/admin/admissions/" + intake

	// Four applicants: Ada and Ben shortlisted (one per programme), Cleo waitlisted for Maths
	// (one place), Dan still undecided.
	ada := s.apply(t, "Ada", s.csc)
	ben := s.apply(t, "Ben", s.mat)
	cleo := s.apply(t, "Cleo", s.mat)
	dan := s.apply(t, "Dan", s.csc)
	s.decide(t, ada.app, 15, "shortlist")
	s.decide(t, ben.app, 16, "shortlist")
	s.decide(t, cleo.app, 13, "waitlist")

	// The lists: Science is not sent; one application blocks sending it.
	st, page, _ := adm.get(base + "/lists")
	if st != 200 || !strings.Contains(page, "Not sent") || !strings.Contains(page, "1 undecided") || strings.Contains(page, ">Send to Dean<") {
		t.Fatalf("lists before deciding: %d", st)
	}
	listPath := base + "/lists/" + s.faculty
	if st, page, _ := adm.post(listPath+"/send", url.Values{}); st != 422 || !strings.Contains(page, "still wait on a decision") {
		t.Fatalf("send too early: %d", st)
	}
	s.decide(t, dan.app, 9, "not_admit")
	if _, page, _ := adm.get(base + "/lists"); !strings.Contains(page, ">Send to Dean<") {
		t.Fatal("no Send to Dean once every application is decided")
	}

	// The officer who is also a Dean sends it, and can't approve it.
	if st, _, to := deanOfficer.post(listPath+"/send", url.Values{}); st != 303 || to != base+"/lists?done=sent" {
		t.Fatalf("send: %d %s", st, to)
	}
	_, page, _ = deanOfficer.get(listPath)
	if !strings.Contains(page, "You sent this list") || strings.Contains(page, "?approve=1") {
		t.Fatal("the sender is offered to approve")
	}
	version := listVersion(t, dean, listPath)
	if st, page, _ := deanOfficer.post(listPath+"/approve", url.Values{"version": {version}}); st != 422 || !strings.Contains(page, "You sent this list, so the Dean must approve or return it") {
		t.Fatalf("sender approves: %d", st)
	}
	// An officer without the Dean's role sees it read-only and can't approve it.
	if _, page, _ := adm.get(listPath); strings.Contains(page, "?approve=1") || !strings.Contains(page, "Waiting on the Dean") {
		t.Fatal("officer's view of a pending list")
	}
	if st, _, _ := adm.post(listPath+"/approve", url.Values{"version": {version}}); st != 403 {
		t.Fatalf("officer approves: %d", st)
	}

	// The Dean: waiting on them; returning needs a comment.
	_, page, _ = dean.get(listPath)
	if !strings.Contains(page, "Waiting on you · sent by") || !strings.Contains(page, "?approve=1") || !strings.Contains(page, "Return with comments") {
		t.Fatal("Dean's page")
	}
	if _, page, _ := dean.get(listPath + "?tab=waitlist"); !strings.Contains(page, "Cleo") || strings.Contains(page, "Ada Ngwa") {
		t.Fatal("waitlist tab")
	}
	if _, page, _ := dean.get(listPath + "?approve=1"); !strings.Contains(page, "Approve 2 admissions?") || !strings.Contains(page, "Signed as") {
		t.Fatal("approve dialog")
	}
	if st, page, _ := dean.post(listPath+"/return", url.Values{"version": {version}}); st != 422 || !strings.Contains(page, "a comment is required") {
		t.Fatalf("return without a comment: %d", st)
	}
	if st, _, to := dean.post(listPath+"/return", url.Values{"version": {version}, "comment": {"Check the Maths cut-off"}}); st != 303 || to != listPath+"?done=returned" {
		t.Fatalf("return: %d %s", st, to)
	}
	if _, page, _ := adm.get(base + "/lists"); !strings.Contains(page, "Returned with comment") || !strings.Contains(page, "Check the Maths cut-off") {
		t.Fatal("returned list on the lists page")
	}

	// Sent again from the list's page (v2), approved by the Dean.
	if st, _, to := adm.post(listPath+"/send", url.Values{"from": {"list"}}); st != 303 || to != listPath+"?done=sent" {
		t.Fatalf("send again: %d %s", st, to)
	}
	version = listVersion(t, dean, listPath)
	if st, _, to := dean.post(listPath+"/approve", url.Values{"version": {version}, "comment": {"Fine"}}); st != 303 || to != listPath+"?done=approved" {
		t.Fatalf("approve: %d %s", st, to)
	}
	if _, page, _ := adm.get(listPath); !strings.Contains(page, "Approved by the Dean") || !strings.Contains(page, " v2") {
		t.Fatal("approved list")
	}

	// Letters: what goes, the preview in both languages, then the report; offers appear.
	_, page, _ = adm.get(base + "/letters")
	if !strings.Contains(page, "Send 4 letters") || !strings.Contains(page, "you are admitted") || !strings.Contains(page, "vous êtes admis") {
		t.Fatal("letters page")
	}
	if _, page, _ := adm.get(base + "/letters?confirm=1"); !strings.Contains(page, "Send now") {
		t.Fatal("letters confirmation")
	}
	st, _, to := adm.post(base+"/letters", url.Values{})
	if st != 303 || !strings.Contains(to, "offers=2") || !strings.Contains(to, "waitlisted=1") || !strings.Contains(to, "not=1") {
		t.Fatalf("send letters: %d %s", st, to)
	}
	if _, page, _ := adm.get(to); !strings.Contains(page, "2 offers made, 1 told they are on the waitlist, 1 told they are not admitted.") {
		t.Fatal("letters report")
	}
	_, page, _ = adm.get(base + "/offers")
	if !strings.Contains(page, "BSC-CSC") || !strings.Contains(page, "Ada Ngwa") || !strings.Contains(page, "Ben Ngwa") {
		t.Fatal("offers board")
	}

	// Ada accepts; the officer records her acceptance fee (a reference is needed).
	offer := s.offerOf(t, ada)
	if st, b := ada.caller.Do("POST", "/v1/me/offers/"+offer+"/accept", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("accept: %d %v", st, b)
	}
	_, page, _ = adm.get(base + "/offers?pay=" + offer)
	if !strings.Contains(page, "Record the acceptance fee of Ada Ngwa") {
		t.Fatal("fee dialog")
	}
	feeVersion := versionIn(t, page)
	if st, page, _ := adm.post(base+"/offers/"+offer+"/fee", url.Values{"version": {feeVersion}, "name": {"Ada Ngwa"},
		"paid_on": {time.Now().Format(time.DateOnly)}}); st != 422 || !strings.Contains(page, "Enter the payment reference.") {
		t.Fatalf("fee without a reference: %d", st)
	}
	if st, _, to := adm.post(base+"/offers/"+offer+"/fee", url.Values{"version": {feeVersion}, "name": {"Ada Ngwa"},
		"reference": {"BANK-778"}, "paid_on": {time.Now().Format(time.DateOnly)}}); st != 303 || !strings.Contains(to, "done=paid") {
		t.Fatalf("record fee: %d %s", st, to)
	} else if _, page, _ := adm.get(to); !strings.Contains(page, "Acceptance fee recorded for Ada Ngwa") || !strings.Contains(page, "BANK-778") ||
		!strings.Contains(page, `href="/admin/matriculation"`) {
		t.Fatal("paid offer")
	}
	s.deliver(t, "admissions.AdmissionFeeConfirmed.v1")
	if _, page, _ := registrar.get("/admin/matriculation"); !strings.Contains(page, "Ada") || !strings.Contains(page, ada.number) {
		t.Fatal("Ada is not on the matriculation ready list")
	}

	// Ben declines: Maths has a place free, which goes to Cleo from the waitlist.
	offer = s.offerOf(t, ben)
	if st, b := ben.caller.Do("POST", "/v1/me/offers/"+offer+"/decline", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("decline: %d %v", st, b)
	}
	_, page, _ = adm.get(base + "/waitlist")
	if !strings.Contains(page, "1 place released") || !strings.Contains(page, "Offer 1 released place") || !strings.Contains(page, "Next for offer") ||
		!strings.Contains(page, "Offers last 72 hours") {
		t.Fatalf("waitlist with a released place: %s", regexp.MustCompile(`(?s)<main.*</main>`).FindString(page))
	}
	if st, _, to := adm.post(base+"/waitlist", url.Values{"programme": {s.mat}}); st != 303 || !strings.HasSuffix(to, "done=offered&n=1") {
		t.Fatalf("offer the waitlist: %d %s", st, to)
	}
	if _, page, _ := adm.get(base + "/waitlist?show=offered"); !strings.Contains(page, "Cleo Ngwa") || !strings.Contains(page, "Offered · 2 days left") {
		t.Fatalf("Cleo waitlist offer: %s", regexp.MustCompile(`(?s)<tbody.*</tbody>`).FindString(page))
	}
	if _, page, _ := dean.get(base + "/waitlist"); strings.Contains(page, "Offer 1 released place") {
		t.Fatal("the Dean is offered to make offers")
	}

	// In French.
	if st, _, _ := dean.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/"}}); st != 303 {
		t.Fatalf("language: %d", st)
	}
	if _, page, _ := dean.get(listPath); !strings.Contains(page, "Liste d'admission") && !strings.Contains(page, "Liste d&#39;admission") ||
		!strings.Contains(page, "Approuvée par le doyen") || !strings.Contains(page, "Parcours d") {
		t.Fatal("the Dean's page in French")
	}
	if _, page, _ := dean.get(base + "/offers"); !strings.Contains(page, "Offres") || !strings.Contains(page, "Libres") {
		t.Fatal("offers in French")
	}
}

// ---------- seeding through the API ----------

type admWebSchool struct {
	a             *App
	slug          string
	idp           *applicantLogins
	faculty, year string
	csc, mat      string
	adm           servertest.Caller
	public        servertest.Caller
	intakeID      string
}

type applicant struct {
	caller servertest.Caller
	app    string
	number string
}

// applicantLogins stands in for Keycloak: applicants sign up there, staff are matriculated there.
type applicantLogins struct {
	fakeLogins
}

func (f *applicantLogins) subject(email string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for sub, l := range f.logins {
		if strings.EqualFold(l.Email, email) {
			return sub
		}
	}
	return ""
}

// admissionsSchool is recordsSchool with M05 on, an admissions officer (adm), the Dean of
// Science (dean) and an admissions officer who is also a Dean of Science (deanofficer).
func admissionsSchool(t *testing.T) admWebSchool {
	t.Helper()
	a, slug := recordsSchool(t)
	idp := &applicantLogins{fakeLogins{logins: map[string]staff.Login{}}}
	a.UseIdentityProvider(idp)
	addPeople(t, a, slug, map[string]string{"adm": "admissions_officer", "dean": "", "deanofficer": "admissions_officer"})
	s := admWebSchool{a: a, slug: slug, idp: idp}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		if _, err := tx.Exec(ctx, `update tenants set licensed_modules = '{M05,M06}', enabled_modules = '{M05,M06}' where id = $1`, tid); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select id::text from org_units where tenant_id = $1 and code = 'SC'`, tid).Scan(&s.faculty); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select id::text from academic_years where tenant_id = $1`, tid).Scan(&s.year); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select id::text from programmes where tenant_id = $1 and code = 'BSC-CSC'`, tid).Scan(&s.csc); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select id::text from programmes where tenant_id = $1 and code = 'BSC-MAT'`, tid).Scan(&s.mat); err != nil {
			return err
		}
		for _, who := range []string{"dean", "deanofficer"} {
			if _, err := tx.Exec(ctx, `insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
				values ($1, $2, $3, 'dean', 'faculty', $4, '2026-01-01', $3)`, uuid.New(), tid, seedID(slug, "user:"+who), s.faculty); err != nil {
				return err
			}
		}
		return nil
	})
	a.Tenants().Forget(tenantBySlug(t, a, slug).ID)
	s.adm = as(t, a, slug, "adm")
	s.public = servertest.Caller{T: t, A: a, Host: slug + ".localhost"}
	return s
}

func apiOK(t *testing.T, what string, want, got int, body map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %d, want %d: %v", what, got, want, body)
	}
}

func bodyVersion(b map[string]any) int { n, _ := b["version"].(float64); return int(n) }

func day(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }

// intake creates and opens an intake: BSc CS 2 places, BSc Maths 1, on file, no form fee and no
// documents (submitted applications go straight to vetting).
func (s *admWebSchool) intake(t *testing.T) string {
	t.Helper()
	st, in := s.adm.Do("POST", "/v1/admissions/intakes", map[string]any{"code": "INT-" + letters(6), "nameEn": "Main intake",
		"nameFr": "Campagne principale", "academicYearId": s.year, "opensOn": day(-1), "closesOn": day(30), "listDueOn": day(40),
		"lettersBy": day(45), "acceptBy": day(60), "formFee": 0, "acceptanceFee": 50000})
	apiOK(t, "create intake", 201, st, in)
	id := in["id"].(string)
	st, in = s.adm.Do("PUT", "/v1/admissions/intakes/"+id+"/programmes", map[string]any{"version": bodyVersion(in), "programmes": []map[string]any{
		{"programmeId": s.csc, "places": 2, "route": "on_file"}, {"programmeId": s.mat, "places": 1, "route": "on_file"}}})
	apiOK(t, "programmes", 200, st, in)
	st, in = s.adm.Do("POST", "/v1/admissions/intakes/"+id+"/open", map[string]any{"version": bodyVersion(in)})
	apiOK(t, "open", 200, st, in)
	s.intakeID = id
	return id
}

// apply signs an applicant up and submits an application with one choice.
func (s *admWebSchool) apply(t *testing.T, given, programme string) applicant {
	t.Helper()
	email := strings.ToLower(given) + "." + strings.ToLower(letters(5)) + "@example.com"
	st, b := s.public.Do("POST", "/v1/applicants", map[string]any{"familyName": "Ngwa", "givenNames": given, "email": email, "locale": "en"})
	apiOK(t, "sign up", 201, st, b)
	who := servertest.Caller{T: t, A: s.a, Host: s.slug + ".localhost", Token: s.idp.subject(email)}
	st, app := who.Do("POST", "/v1/me/applications", map[string]any{"intakeId": s.intakeID})
	apiOK(t, "start", 201, st, app)
	id := app["id"].(string)
	st, app = who.Do("PATCH", "/v1/me/applications/"+id, map[string]any{"version": bodyVersion(app),
		"personal": map[string]any{"familyName": "Ngwa", "givenNames": given, "dateOfBirth": "2007-03-14", "sex": "female",
			"nationality": "Cameroonian", "email": email, "phone": "+237670000001"},
		"choices": []string{programme}, "exam": map[string]any{"kind": "gce", "series": "A", "session": "2026", "subjects": []map[string]any{{"name": "Maths", "grade": "A"}}}})
	apiOK(t, "fill", 200, st, app)
	st, app = who.Do("POST", "/v1/me/applications/"+id+"/submit", map[string]any{"version": bodyVersion(app)})
	apiOK(t, "submit", 200, st, app)
	return applicant{caller: who, app: id, number: app["number"].(string)}
}

// decide scores an application and decides it.
func (s *admWebSchool) decide(t *testing.T, id string, score float64, outcome string) {
	t.Helper()
	st, app := s.adm.Do("GET", "/v1/admissions/applications/"+id, nil)
	apiOK(t, "get", 200, st, app)
	st, app = s.adm.Do("POST", "/v1/admissions/applications/"+id+"/score", map[string]any{"version": bodyVersion(app), "score": score})
	apiOK(t, "score", 200, st, app)
	body := map[string]any{"version": bodyVersion(app), "outcome": outcome}
	if outcome == "not_admit" {
		body["reason"] = "below the cut-off"
	}
	st, app = s.adm.Do("POST", "/v1/admissions/applications/"+id+"/decision", body)
	apiOK(t, "decide", 200, st, app)
}

// offerOf is the applicant's latest offer.
func (s *admWebSchool) offerOf(t *testing.T, who applicant) string {
	t.Helper()
	st, mine := who.caller.Do("GET", "/v1/me/applications/"+who.app, nil)
	apiOK(t, "mine", 200, st, mine)
	offers, _ := mine["offers"].([]any)
	if len(offers) == 0 {
		t.Fatalf("no offer: %v", mine)
	}
	return offers[len(offers)-1].(map[string]any)["id"].(string)
}

// deliver runs the events of a type so far through their subscribers, as the worker would.
func (s *admWebSchool) deliver(t *testing.T, typ string) {
	t.Helper()
	ctx := actor.With(tenancy.With(context.Background(), tenantBySlug(t, s.a, s.slug)), actor.System(actor.KindSystem))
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

var listVersionField = regexp.MustCompile(`name="version" value="(\d+)"`)

// listVersion is the list's version, read from the Dean's approve dialog.
func listVersion(t *testing.T, dean browser, path string) string {
	t.Helper()
	_, page, _ := dean.get(path + "?approve=1")
	m := listVersionField.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no version in the approve dialog")
	}
	return m[1]
}
