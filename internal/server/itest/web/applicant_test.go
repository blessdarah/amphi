//go:build integration

package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/staff"
	"unisys/internal/identity"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// applicantIdP stands in for Keycloak at sign-up: one login per email, and it can be down.
type applicantIdP struct {
	mu       sync.Mutex
	logins   map[string]staff.Login
	invites  int
	failNext bool
}

func (f *applicantIdP) CreateLogin(_ context.Context, _ string, l staff.Login) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return "", errors.New("keycloak down")
	}
	for _, x := range f.logins {
		if strings.EqualFold(x.Email, l.Email) {
			return "", staff.ErrLoginExists
		}
	}
	sub := uuid.NewString()
	f.logins[sub] = l
	return sub, nil
}
func (f *applicantIdP) SendInvite(context.Context, string, string, time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invites++
	return nil
}
func (f *applicantIdP) UpdateLogin(context.Context, string, string, staff.Login) error { return nil }
func (f *applicantIdP) SetEnabled(context.Context, string, string, bool) error         { return nil }
func (f *applicantIdP) DeleteLogin(_ context.Context, _, sub string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.logins, sub)
	return nil
}

// anon is a browser with no session: it keeps the cookies it is given.
type anon struct {
	t       *testing.T
	a       *App
	host    string
	cookies map[string]string
	lang    string
}

func (b *anon) do(method, path string, form url.Values, headers map[string]string) (int, string, string) {
	b.t.Helper()
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.Host = b.host
	for k, v := range b.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	if b.lang != "" {
		req.Header.Set("Accept-Language", b.lang)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	b.a.Handler().ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		b.cookies[c.Name] = c.Value
	}
	return rec.Code, rec.Body.String(), rec.Header().Get("Location")
}

// sessionFor signs a user in by id (an applicant's id isn't a seed id).
func sessionFor(t *testing.T, a *App, slug string, user uuid.UUID) browser {
	t.Helper()
	b := browser{t: t, a: a, host: slug + ".localhost", cookie: "test-" + slug + "-" + user.String(), csrf: "csrf-" + user.String()[:8]}
	h := sha256.Sum256([]byte(b.cookie))
	now := time.Now()
	err := a.DB().Tx(asTenant(t, a, slug), func(ctx context.Context) error {
		return identity.WebSessions{}.SaveSession(ctx, identity.Session{IDHash: h[:], UserID: user,
			CSRF: b.csrf, IDToken: "x", CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)})
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// uploadFile posts a multipart form with one file of the given content.
func (b browser) uploadFile(path string, fields map[string]string, content []byte) (int, string, string) {
	b.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	h := map[string][]string{"Content-Disposition": {`form-data; name="file"; filename="slip.png"`}, "Content-Type": {"image/png"}}
	w, _ := mw.CreatePart(h)
	_, _ = w.Write(content)
	_ = mw.Close()
	return b.send("POST", path, &body, mw.FormDataContentType(), true)
}

func vnum(m map[string]any) int { n, _ := m["version"].(float64); return int(n) }

func day0(days int) string { return time.Now().AddDate(0, 0, days).Format(time.DateOnly) }

func ok(t *testing.T, what string, cond bool, body string) {
	t.Helper()
	if !cond {
		if len(body) > 4000 {
			body = body[:4000]
		}
		t.Fatalf("%s: %s", what, body)
	}
}

// The applicant portal (M05, Paper Applicant P0–P3) through the real router: the public
// landing without a session, signing up (its own CSRF, a duplicate email, the identity
// provider down), every step of the form with uploads, submitting, a document sent back and
// re-uploaded, the letter, accepting the offer, the acceptance fee, matriculation on the same
// account, French, and who gets sent where.
func TestWebApplicantPortal(t *testing.T) {
	a := integrationApp(t)
	idp := &applicantIdP{logins: map[string]staff.Login{}}
	a.UseIdentityProvider(idp)
	slug := throwawaySchool(t)
	licenceModules(t, slug, "M05", "M06")
	addPeople(t, a, slug, map[string]string{"adm": "admissions_officer", "dean": ""})
	faculty, dept, dept2 := uuid.New(), uuid.New(), uuid.New()
	prog, prog2, prog3, year := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var tid uuid.UUID
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		tid = id
		n := time.Now()
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{`update tenants set status = 'active', enabled_modules = '{M05,M06}' where id = $1`, []any{id}},
			{`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
				values ($1,$2,$3,$4,$5,'published',1,now())`, []any{year, id, fmt.Sprintf("%d/%02d", n.Year(), (n.Year()+1)%100),
				time.Date(n.Year(), 1, 1, 0, 0, 0, 0, time.UTC), time.Date(n.Year(), 12, 31, 0, 0, 0, 0, time.UTC)}},
			{`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
				($1,$4,'faculty','SC','Science','Sciences',null),($2,$4,'department','CSC','CS','Info',$1),($3,$4,'department','MAT','Maths','Maths',$1)`,
				[]any{faculty, dept, dept2, id}},
			{`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
				($1,$2,$2,0),($1,$3,$3,0),($1,$4,$4,0),($1,$2,$3,1),($1,$2,$4,1)`, []any{id, faculty, dept, dept2}},
			{`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
				levels, total_credits, mode, status, activated_at) values
				($1,$4,$5,'BSC-CSC','Computer Science','Informatique','licence','BSc','Licence',3,180,'full_time','active',now()),
				($2,$4,$6,'BSC-MAT','Mathematics','Mathématiques','licence','BSc','Licence',3,180,'full_time','active',now()),
				($3,$4,$6,'HND-NUR','Nursing','Soins infirmiers','licence','HND','HND',3,180,'full_time','active',now())`,
				[]any{prog, prog2, prog3, id, dept, dept2}},
			{`insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status, submitted_at, approved_at, version) values
				($1,$3,$4,$6,1,2020,'x','approved',now(),now(),2),($2,$3,$5,$7,1,2020,'x','approved',now(),now(),2)`,
				[]any{uuid.New(), uuid.New(), id, prog, prog2, dept, dept2}},
			{`insert into institution_profiles (id, tenant_id, acronym, email, website, matricule_format)
				values ($1,$2,'TST','r@test.localhost','https://test.localhost','{YY}{FAC}{SEQ:4}')
				on conflict (tenant_id) do update set matricule_format = excluded.matricule_format`, []any{uuid.New(), id}},
			{`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
				values ($1, $2, $3, 'dean', 'faculty', $4, '2026-01-01', $3)`, []any{uuid.New(), id, seedID(slug, "user:dean"), faculty}},
		} {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	})
	a.Tenants().Forget(tid)
	adm, dean, registrar := as(t, a, slug, "adm"), as(t, a, slug, "dean"), as(t, a, slug, "registrar")

	// An open intake: CS and Maths on file, Nursing by concours; a birth certificate and an exam slip.
	st, in := adm.Do("POST", "/v1/admissions/intakes", map[string]any{"code": "INT-" + letters(6), "nameEn": "Main intake",
		"nameFr": "Campagne principale", "academicYearId": year.String(), "opensOn": day0(-1), "closesOn": day0(30), "listDueOn": day0(40),
		"lettersBy": day0(45), "acceptBy": day0(60), "formFee": 10000, "acceptanceFee": 50000})
	ok(t, "intake", st == 201, fmt.Sprint(in))
	intake := in["id"].(string)
	st, in = adm.Do("PUT", "/v1/admissions/intakes/"+intake+"/programmes", map[string]any{"version": vnum(in), "programmes": []map[string]any{
		{"programmeId": prog.String(), "places": 2, "route": "on_file", "requirementEn": "Two A level passes"},
		{"programmeId": prog2.String(), "places": 1, "route": "on_file"},
		{"programmeId": prog3.String(), "places": 5, "route": "concours", "examOn": day0(35)}}})
	ok(t, "programmes", st == 200, fmt.Sprint(in))
	st, in = adm.Do("PUT", "/v1/admissions/intakes/"+intake+"/documents", map[string]any{"version": vnum(in), "documents": []map[string]any{
		{"key": "birth_certificate", "labelEn": "Birth certificate", "labelFr": "Acte de naissance", "required": true},
		{"key": "exam_slip", "labelEn": "Exam result slip", "labelFr": "Relevé de notes", "required": false}}})
	ok(t, "documents", st == 200, fmt.Sprint(in))
	st, in = adm.Do("POST", "/v1/admissions/intakes/"+intake+"/open", map[string]any{"version": vnum(in)})
	ok(t, "open", st == 200, fmt.Sprint(in))

	// P0 · the public landing, without a session.
	pub := &anon{t: t, a: a, host: slug + ".localhost", cookies: map[string]string{}}
	st, body, _ := pub.do("GET", "/apply", nil, nil)
	ok(t, "landing", st == 200 && strings.Contains(body, "Applications are open.") && strings.Contains(body, "Main intake") &&
		strings.Contains(body, "BSC-CSC") && strings.Contains(body, "Two A level passes") && strings.Contains(body, "Entrance exam (concours)") &&
		strings.Contains(body, "10,000 XAF") && strings.Contains(body, "Birth certificate") && strings.Contains(body, `href="/apply/signup?intake=`+intake+`"`) &&
		strings.Contains(body, "/auth/login?next=%2Fapply"), body)

	// French: the language switch sets a cookie for someone not signed in.
	fr := &anon{t: t, a: a, host: slug + ".localhost", cookies: map[string]string{}}
	st, _, to := fr.do("GET", "/apply/language?lang=fr&next=/apply", nil, nil)
	ok(t, "switch to French", st == 303 && to == "/apply" && fr.cookies["lang"] == "fr", to)
	st, body, _ = fr.do("GET", "/apply", nil, nil)
	ok(t, "French landing", st == 200 && strings.Contains(body, `<html lang="fr">`) && strings.Contains(body, "Les candidatures sont ouvertes.") &&
		strings.Contains(body, "Campagne principale") && strings.Contains(body, "Acte de naissance"), body)
	if st, _, to := fr.do("GET", "/apply/language?lang=fr&next=//evil.example", nil, nil); st != 303 || to != "/apply" {
		t.Fatalf("open redirect: %d %s", st, to)
	}

	// AP-02 · sign up. The form's token sits in a cookie and the form; without both, refused.
	st, body, _ = pub.do("GET", "/apply/signup?intake="+intake, nil, nil)
	tok := first(t, `name="_signup" value="([^"]+)"`, body)
	ok(t, "sign-up form", st == 200 && tok == pub.cookies["apply_csrf"] && strings.Contains(body, "Main intake"), body)
	email := "brenda." + strings.ToLower(letters(5)) + "@example.com"
	form := url.Values{"_signup": {tok}, "intake": {intake}, "givenNames": {"Brenda"}, "familyName": {"Ngwa"}, "email": {email},
		"phone": {"+237670000001"}, "dateOfBirth": {"2007-03-14"}, "locale": {"en"}}
	noCookie := &anon{t: t, a: a, host: pub.host, cookies: map[string]string{}}
	st, body, _ = noCookie.do("POST", "/apply/signup", form, nil)
	ok(t, "no cookie", st == 403 && strings.Contains(body, "This form has expired"), body)
	st, _, _ = pub.do("POST", "/apply/signup", form, map[string]string{"Origin": "http://evil.localhost"})
	ok(t, "other origin", st == 403, "")
	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("email", "not-an-email")
	st, body, _ = pub.do("POST", "/apply/signup", bad, nil)
	ok(t, "bad email", st == 422 && strings.Contains(body, "Enter an email address"), body)
	idp.failNext = true
	st, body, _ = pub.do("POST", "/apply/signup", form, nil)
	ok(t, "identity provider down", st == 502 && strings.Contains(body, "We couldn&#39;t create your sign-in just now"), body)
	st, _, to = pub.do("POST", "/apply/signup", form, nil)
	ok(t, "signed up", st == 303 && to == "/apply/signup/sent?invite=sent" && idp.invites == 1, to)
	st, body, _ = pub.do("GET", to, nil, nil)
	ok(t, "check your email", st == 200 && strings.Contains(body, "Check your email to set your password"), body)
	st, body, _ = pub.do("POST", "/apply/signup", form, nil)
	ok(t, "duplicate email", st == 409 && strings.Contains(body, "Someone has already signed up with this email address"), body)

	// Signed in as the applicant (Keycloak isn't needed to test what follows sign-in).
	var user uuid.UUID
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select user_id from applicants where email = $1`, email).Scan(&user)
	})
	me := sessionFor(t, a, slug, user)
	// The student and staff Homes send an applicant here.
	if st, _, to := me.get("/"); st != 303 || to != "/apply" {
		t.Fatalf("student home: %d %s", st, to)
	}
	if st, _, to := me.get("/home"); st != 303 || to != "/apply" {
		t.Fatalf("staff home: %d %s", st, to)
	}
	st, body, _ = me.get("/apply")
	ok(t, "signed-in landing", st == 200 && strings.Contains(body, `action="/apply/intakes/`+intake+`/start"`), body)
	st, _, to = me.post("/apply/intakes/"+intake+"/start", url.Values{})
	ok(t, "start", st == 303 && strings.HasSuffix(to, "/personal"), to)
	appPath := strings.TrimSuffix(to, "/personal")
	appID := strings.TrimPrefix(appPath, "/apply/applications/")
	// starting again opens the same application
	if st, _, to := me.post("/apply/intakes/"+intake+"/start", url.Values{}); st != 303 || to != appPath {
		t.Fatalf("start again: %d %s", st, to)
	}

	// 1 · personal details (prefilled from the sign-up)
	st, body, _ = me.get(appPath + "/personal")
	ok(t, "personal form", st == 200 && strings.Contains(body, `value="Brenda"`) && strings.Contains(body, "Step 1 of 5"), body)
	ver := hidden(t, body, "version")
	st, body, _ = me.post(appPath+"/personal", url.Values{"version": {ver}, "givenNames": {"Brenda"}, "familyName": {""}, "dateOfBirth": {"2007-03-14"}})
	ok(t, "personal missing name", st == 422 && strings.Contains(body, "Fill this in."), body)
	st, _, to = me.post(appPath+"/personal", url.Values{"version": {ver}, "givenNames": {"Brenda"}, "familyName": {"Ngwa"}, "dateOfBirth": {"2007-03-14"},
		"placeOfBirth": {"Bamenda"}, "sex": {"female"}, "nationality": {"Cameroonian"}, "phone": {"+237670000001"}})
	ok(t, "personal saved", st == 303 && to == appPath+"/choices", to)

	// 2 · programme choice: add two, reorder without JavaScript; a concours programme conflicts.
	choose := func(fields url.Values) (int, string, string) {
		_, b, _ := me.get(appPath + "/choices")
		fields.Set("version", hidden(t, b, "version"))
		return me.post(appPath+"/choices", fields)
	}
	if st, _, to := choose(url.Values{"do": {"add"}, "programme": {prog.String()}}); st != 303 || to != appPath+"/choices" {
		t.Fatalf("add 1: %d %s", st, to)
	}
	if st, _, _ := choose(url.Values{"do": {"add"}, "programme": {prog2.String()}}); st != 303 {
		t.Fatalf("add 2: %d", st)
	}
	st, body, _ = choose(url.Values{"do": {"add"}, "programme": {prog3.String()}})
	ok(t, "concours conflict", st == 422 && strings.Contains(body, "Concours programmes can&#39;t be mixed"), body)
	if st, _, _ := choose(url.Values{"do": {"down:0"}}); st != 303 {
		t.Fatalf("move down: %d", st)
	}
	st, body, _ = me.get(appPath + "/choices")
	ok(t, "reordered", st == 200 && strings.Index(body, "Mathematics") < strings.Index(body, "Computer Science") && strings.Contains(body, "2 of 3"), body)
	if st, _, to := choose(url.Values{"do": {"next"}}); st != 303 || to != appPath+"/exam" {
		t.Fatalf("next: %d %s", st, to)
	}

	// 3 · exam results (GCE subjects and grades)
	_, body, _ = me.get(appPath + "/exam")
	ver = hidden(t, body, "version")
	st, body, _ = me.post(appPath+"/exam", url.Values{"version": {ver}, "kind": {"gce"}, "session": {"2026"}})
	ok(t, "no subjects", st == 422 && strings.Contains(body, "Add at least one subject"), body)
	st, _, to = me.post(appPath+"/exam", url.Values{"version": {ver}, "kind": {"gce"}, "session": {"2026"}, "centre": {"Bamenda"},
		"subject0": {"Mathematics"}, "grade0": {"A"}, "subject1": {"Physics"}, "grade1": {"B"}})
	ok(t, "exam saved", st == 303 && to == appPath+"/documents", to)

	// 4 · documents through the files module; a file too large is refused on its row.
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	st, body, _ = me.get(appPath + "/documents")
	ok(t, "documents", st == 200 && strings.Contains(body, `id="doc-birth_certificate"`) && strings.Contains(body, "Missing"), body)
	ver = hidden(t, body, "version")
	st, body, _ = me.uploadFile(appPath+"/documents/exam_slip", map[string]string{"version": ver}, append(png, bytes.Repeat([]byte{0}, 6<<20)...))
	ok(t, "too large", st == 422 && strings.Contains(body, "larger than 5 MB"), body)
	st, _, to = me.uploadFile(appPath+"/documents/birth_certificate", map[string]string{"version": ver}, png)
	ok(t, "uploaded", st == 303 && to == appPath+"/documents#doc-birth_certificate", to)
	st, body, _ = me.get(appPath + "/documents")
	ok(t, "uploaded row", st == 200 && strings.Contains(body, "Uploaded") && strings.Contains(body, appPath+"/documents/birth_certificate/file"), body)

	// 5 · review and submit: the box must be ticked.
	st, body, _ = me.get(appPath + "/review")
	ok(t, "review", st == 200 && strings.Contains(body, "Brenda Ngwa") && strings.Contains(body, "2nd choice") && strings.Contains(body, "Mathematics A"), body)
	ver = hidden(t, body, "version")
	st, body, _ = me.post(appPath+"/submit", url.Values{"version": {ver}})
	ok(t, "not confirmed", st == 422 && strings.Contains(body, "Tick the box"), body)
	st, _, to = me.post(appPath+"/submit", url.Values{"version": {ver}, "confirm": {"yes"}})
	ok(t, "submitted", st == 303 && to == appPath+"?sent=submitted", to)
	st, body, _ = me.get(to)
	number := first(t, `(APP-\d{4}-\d{5})`, body)
	ok(t, "AP-04 pay at the bank", st == 200 && strings.Contains(body, "Your application is submitted") && strings.Contains(body, "Waiting for the fee to be recorded") &&
		strings.Contains(body, "Payment reference") && strings.Contains(body, "10,000 XAF") && strings.Contains(body, "Withdraw"), body)
	if st, _, to := me.get(appPath + "/personal"); st != 303 || to != appPath {
		t.Fatalf("a submitted application isn't editable: %d %s", st, to)
	}

	// Admissions records the fee, then asks for a clearer birth certificate.
	st, app := adm.Do("GET", "/v1/admissions/applications/"+appID, nil)
	ok(t, "officer reads", st == 200 && app["number"] == number, fmt.Sprint(app))
	st, app = adm.Do("POST", "/v1/admissions/applications/"+appID+"/fee", map[string]any{"version": vnum(app), "reference": "BANK-" + letters(5), "paidOn": day0(0)})
	ok(t, "fee", st == 200, fmt.Sprint(app))
	st, app = adm.Do("POST", "/v1/admissions/applications/"+appID+"/documents/birth_certificate/reject", map[string]any{"version": vnum(app),
		"reason": "The photo is blurred: send a sharp scan", "deadline": time.Now().Add(7 * 24 * time.Hour).Format(time.RFC3339)})
	ok(t, "reject", st == 200 && app["status"] == "needs_info", fmt.Sprint(app))
	deliverAll(t, a, slug, "admissions.ApplicationNeedsInfo.v1")

	// Needs info: the reason, the deadline, the notice, and a re-upload.
	st, body, _ = me.get(appPath)
	ok(t, "action needed", st == 200 && strings.Contains(body, "Action needed") && strings.Contains(body, "The photo is blurred") &&
		strings.Contains(body, "Upload a clearer Birth certificate") && strings.Contains(body, "a document needs another upload") &&
		strings.Contains(body, `name="to" value="`+appPath+`"`) && strings.Contains(body, "Recorded"), body)
	if _, body, _ := me.get("/apply/notices"); !strings.Contains(body, "a document needs another upload") {
		t.Fatalf("notices: %s", body)
	}
	ver = hidden(t, body, "version")
	st, _, to = me.uploadFile(appPath+"/documents/birth_certificate", map[string]string{"version": ver}, png)
	ok(t, "re-uploaded", st == 303 && to == appPath+"?sent=document", to)
	st, body, _ = me.get(to)
	ok(t, "back in review", st == 200 && strings.Contains(body, "the new copy is sent") && strings.Contains(body, "Under review") && !strings.Contains(body, "Action needed"), body)

	// The officer decides; the Dean approves the list; the letters go out.
	_, app = adm.Do("GET", "/v1/admissions/applications/"+appID, nil)
	st, app = adm.Do("POST", "/v1/admissions/applications/"+appID+"/documents/birth_certificate/verify", map[string]any{"version": vnum(app)})
	ok(t, "verify", st == 200, fmt.Sprint(app))
	st, app = adm.Do("POST", "/v1/admissions/applications/"+appID+"/score", map[string]any{"version": vnum(app), "score": 15.5})
	ok(t, "score", st == 200, fmt.Sprint(app))
	st, app = adm.Do("POST", "/v1/admissions/applications/"+appID+"/decision", map[string]any{"version": vnum(app), "outcome": "shortlist"})
	ok(t, "decide", st == 200, fmt.Sprint(app))
	st, l := adm.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+faculty.String()+"/send", nil)
	ok(t, "send list", st == 200, fmt.Sprint(l))
	st, l = dean.Do("POST", "/v1/admissions/intakes/"+intake+"/lists/"+faculty.String()+"/approve", map[string]any{"version": vnum(l)})
	ok(t, "approve list", st == 200, fmt.Sprint(l))
	st, l = adm.Do("POST", "/v1/admissions/intakes/"+intake+"/letters", nil)
	ok(t, "letters", st == 200, fmt.Sprint(l))
	deliverAll(t, a, slug, "admissions.DecisionLetterSent.v1")

	// P2 · the letter: a place in the 1st choice (Mathematics, after the reorder); accept it.
	st, body, _ = me.get(appPath)
	ok(t, "decision ready", st == 200 && strings.Contains(body, "Your decision is ready") && strings.Contains(body, appPath+"/decision"), body)
	st, body, _ = me.get(appPath + "/decision")
	ok(t, "letter", st == 200 && strings.Contains(body, "You have a place in your 1st choice") && strings.Contains(body, "Mathematics") &&
		strings.Contains(body, "Accept the offer") && strings.Contains(body, "Decline the offer"), body)
	_, body, _ = me.get(appPath + "/decision?confirm=accept")
	offerAction := first(t, `action="(/apply/offers/[0-9a-f-]+/accept)"`, body)
	ver = hidden(t, body, "version")
	st, _, to = me.post(offerAction, url.Values{"version": {ver}, "application": {appID}})
	ok(t, "accepted", st == 303 && to == appPath+"/decision?done=accepted", to)
	st, body, _ = me.get(to)
	ok(t, "acceptance fee", st == 200 && strings.Contains(body, "Offer accepted") && strings.Contains(body, "Acceptance fee") &&
		strings.Contains(body, "50,000 XAF") && strings.Contains(body, "Waiting for the fee to be recorded") && strings.Contains(body, number), body)
	offerID := strings.TrimSuffix(strings.TrimPrefix(offerAction, "/apply/offers/"), "/accept")
	st, o := adm.Do("POST", "/v1/admissions/offers/"+offerID+"/acceptance-fee", map[string]any{"version": 2, // accepted: one change after made
		"reference": "BANK-778", "paidOn": day0(0)})
	ok(t, "acceptance fee recorded", st == 200 && o["status"] == "paid", fmt.Sprint(o))
	st, body, _ = me.get(appPath + "/decision")
	ok(t, "on the list", st == 200 && strings.Contains(body, "Place confirmed") && strings.Contains(body, "You&#39;re on the matriculation list") &&
		strings.Contains(body, "Your account becomes a student account"), body)

	// French, signed in: saved on the account.
	if st, _, to := me.post("/apply/language", url.Values{"lang": {"fr"}, "next": {appPath}}); st != 303 || to != appPath {
		t.Fatalf("language: %d %s", st, to)
	}
	st, body, _ = me.get(appPath + "/decision")
	ok(t, "French decision", st == 200 && strings.Contains(body, "Votre décision") && strings.Contains(body, "Place confirmée"), body)

	// Staff go to their Home from /apply.
	if st, _, to := webSession(t, a, slug, "registrar").get("/apply"); st != 303 || to != "/home" {
		t.Fatalf("staff: %d %s", st, to)
	}
	// P3 · matriculation on the same account: the student portal takes over.
	deliverAll(t, a, slug, "admissions.AdmissionFeeConfirmed.v1")
	st, b := registrar.Do("POST", "/v1/matriculation/batches", map[string]any{"candidateIds": []string{appID}})
	ok(t, "matriculate", st == 200, fmt.Sprint(b))
	if st, _, to := me.get("/apply"); st != 303 || to != "/" {
		t.Fatalf("student: %d %s", st, to)
	}
	if st, _, to := me.get(appPath); st != 303 || to != "/" {
		t.Fatalf("student on an applicant page: %d %s", st, to)
	}
}

// deliverAll runs the events of a type so far through their subscribers, as the worker would.
func deliverAll(t *testing.T, a *App, slug, typ string) {
	t.Helper()
	ctx := actor.With(tenancy.With(context.Background(), tenantBySlug(t, a, slug)), actor.System(actor.KindSystem))
	var events []outbox.Envelope
	err := a.DB().ReadTx(ctx, func(ctx context.Context) error {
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
		if err := a.Deliver(ctx, e); err != nil {
			t.Fatalf("deliver %s: %v", e.Type, err)
		}
	}
}
