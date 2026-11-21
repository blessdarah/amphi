//go:build integration

package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/identity"
	"unisys/internal/platform/actor"
	"unisys/internal/tenancy"
)

// browser is a signed-in web app user: a session row made directly (Keycloak isn't needed
// to test what happens after sign-in) and its cookie.
type browser struct {
	t      *testing.T
	a      *App
	host   string
	cookie string
	csrf   string
}

// webSession signs user in to the web app of school slug.
func webSession(t *testing.T, a *App, slug, user string) browser {
	t.Helper()
	b := browser{t: t, a: a, host: slug + ".localhost", cookie: "test-" + slug + "-" + user + "-" + time.Now().Format("150405.000000"), csrf: "csrf-" + user}
	h := sha256.Sum256([]byte(b.cookie))
	now := time.Now()
	err := a.DB().Tx(asTenant(t, a, slug), func(ctx context.Context) error {
		return identity.WebSessions{}.SaveSession(ctx, identity.Session{IDHash: h[:], UserID: seedID(slug, "user:"+user),
			CSRF: b.csrf, IDToken: "x", CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)})
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// send makes a request and returns the status, the body and where it redirects to.
func (b browser) send(method, path string, body io.Reader, contentType string, csrf bool) (int, string, string) {
	b.t.Helper()
	req := httptest.NewRequest(method, path, body)
	req.Host = b.host
	if b.cookie != "" {
		req.Header.Set("Cookie", "session="+b.cookie)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if csrf {
		req.Header.Set(identity.CSRFHeader, b.csrf)
	}
	rec := httptest.NewRecorder()
	b.a.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String(), rec.Header().Get("Location")
}

func (b browser) get(path string) (int, string, string) { return b.send("GET", path, nil, "", false) }

func (b browser) post(path string, form url.Values) (int, string, string) {
	return b.send("POST", path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", true)
}

func TestWebSignInGuards(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	anon := browser{t: t, a: a, host: slug + ".localhost"}

	// Not signed in: off to sign-in, and back here afterwards.
	if st, _, to := anon.get("/setup/ids"); st != 302 || to != "/auth/login?next=%2Fsetup%2Fids" {
		t.Fatalf("anonymous: %d %s", st, to)
	}
	// An unknown or ended session counts as signed out.
	stale := anon
	stale.cookie = "nope"
	if st, _, to := stale.get("/setup"); st != 302 || !strings.HasPrefix(to, "/auth/login") {
		t.Fatalf("stale cookie: %d %s", st, to)
	}
	// Posting needs a session and its CSRF token.
	sa := webSession(t, a, slug, "sysadmin")
	if st, _, _ := anon.post("/setup/welcome", url.Values{"do": {"next"}}); st != 403 {
		t.Fatalf("anonymous post: %d", st)
	}
	forged := sa
	forged.csrf = "wrong"
	if st, _, _ := forged.post("/setup/welcome", url.Values{"do": {"next"}}); st != 403 {
		t.Fatalf("bad csrf: %d", st)
	}
	if st, _, _ := sa.send("POST", "/setup/welcome", strings.NewReader("do=next&_csrf="+sa.csrf), "application/x-www-form-urlencoded", false); st == 403 {
		t.Fatal("csrf as a form field is accepted too")
	}
	// Only the system administrator runs set-up.
	if st, body, _ := webSession(t, a, slug, "registrar").get("/setup"); st != 403 || !strings.Contains(body, "Only the system administrator") {
		t.Fatalf("registrar: %d", st)
	}
	// Problem pages for sign-in are plain pages.
	if st, body, _ := anon.get("/auth/problem?code=no_account"); st != 200 || !strings.Contains(body, "No account here") {
		t.Fatalf("problem page: %d", st)
	}
}

// A-01: the set-up wizard, from a new school to "set up", through the web app.
func TestSetupWizard(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	licenceModules(t, slug, "M05", "M06", "M07", "M08", "M09", "M10", "M11", "M12", "M13", "M14", "M15", "M16",
		"M17", "M18", "M19", "M20", "M22", "M23", "M24", "M29")
	sa := webSession(t, a, slug, "sysadmin")

	step := func(path string, form url.Values, wantStatus int, wantTo string) string {
		t.Helper()
		form.Set("do", "next")
		st, body, to := sa.post(path, form)
		if st != wantStatus || to != wantTo {
			t.Fatalf("POST %s: %d → %q (want %d → %q)\n%s", path, st, to, wantStatus, wantTo, body)
		}
		return body
	}

	if st, _, to := sa.get("/setup"); st != 303 || to != "/setup/welcome" {
		t.Fatalf("start: %d %s", st, to)
	}
	if st, _, to := sa.get("/setup/modules"); st != 303 || to != "/setup/welcome" { // no skipping ahead
		t.Fatalf("skip: %d %s", st, to)
	}
	if st, body, _ := sa.get("/setup/welcome"); st != 200 || !strings.Contains(body, "Welcome. Let") || !strings.Contains(body, `aria-current="step"`) {
		t.Fatalf("welcome: %d", st)
	}

	// 1 · Welcome
	if body := step("/setup/welcome", url.Values{"nameEn": {"Highlands University"}, "acronym": {"H"}, "defaultLocale": {"en"}}, 422, ""); !strings.Contains(body, "2 to 10 letters") {
		t.Fatal("short code error not shown")
	}
	step("/setup/welcome", url.Values{"nameEn": {"Highlands University"}, "acronym": {"hu"}, "defaultLocale": {"en"}}, 303, "/setup/identity")

	// 2 · Identity, then the logo
	if body := step("/setup/identity", url.Values{"nameEn": {"Highlands University"}, "nameFr": {"Université des Hautes Terres"},
		"country": {"CM"}, "region": {"North-West"}, "email": {"registrar"}, "phone": {"6 77 12 34 56"}}, 422, ""); !strings.Contains(body, "Enter an email address") {
		t.Fatal("email error not shown")
	}
	step("/setup/identity", url.Values{"nameEn": {"Highlands University"}, "nameFr": {"Université des Hautes Terres"}, "motto": {"Knowledge for service"},
		"country": {"CM"}, "region": {"North-West"}, "email": {""}, "phone": {"6 77 12 34 56"}}, 303, "/setup/campuses")
	upload := func(name string, content []byte) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("logo", name)
		_, _ = fw.Write(content)
		_ = mw.Close()
		st, _, _ := sa.send("POST", "/setup/identity/logo", &buf, mw.FormDataContentType(), true)
		return st
	}
	if st := upload("crest.svg", []byte("<svg/>")); st != 422 {
		t.Fatalf("svg logo: %d", st)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	if st := upload("crest.png", png); st != 303 {
		t.Fatalf("png logo: %d", st)
	}
	if st, body, _ := (browser{t: t, a: a, host: slug + ".localhost"}).get("/institution/logo"); st != 200 || body != string(png) {
		t.Fatalf("logo served to anyone: %d", st)
	}

	// 3 · Campuses: at least one; the first is main; another can be made main
	step("/setup/campuses", url.Values{}, 422, "")
	for _, c := range [][2]string{{"Main campus", "Bambili"}, {"Bamenda town campus", "Bamenda"}} {
		if st, body, to := sa.post("/setup/campuses/add", url.Values{"name": {c[0]}, "town": {c[1]}}); st != 303 || to != "/setup/campuses" {
			t.Fatalf("add %s: %d %s\n%s", c[0], st, to, body)
		}
	}
	if st, body, _ := sa.post("/setup/campuses/add", url.Values{"name": {"Annex"}, "town": {""}}); st != 422 || !strings.Contains(body, "Say which town") {
		t.Fatalf("no town: %d", st)
	}
	campuses, err := a.Services().Campus.List(sessionCtx(t, a, slug), nil)
	if err != nil || len(campuses) != 2 || !campuses[0].IsMain || campuses[0].Code != "MAIN" || campuses[1].Code != "BAMENDA" {
		t.Fatalf("campuses: %+v %v", campuses, err)
	}
	if st, _, _ := sa.post("/setup/campuses/"+campuses[1].ID.String()+"/main", url.Values{"version": {"1"}}); st != 303 {
		t.Fatalf("make main: %d", st)
	}
	if c, _ := a.Services().Campus.Get(sessionCtx(t, a, slug), campuses[1].ID); !c.IsMain {
		t.Fatal("Bamenda is not main")
	}
	step("/setup/campuses", url.Values{}, 303, "/setup/ids")

	// 4 · IDs and conventions, with the live preview
	if st, body, _ := sa.get("/setup/ids/preview?matriculeFormat=" + url.QueryEscape("HU{YY}-{FAC}-{SEQ:4}")); st != 200 || !strings.Contains(body, "-CS-0412") {
		t.Fatalf("preview: %d %s", st, body)
	}
	step("/setup/ids", url.Values{"matriculeFormat": {"HU{YY}-{FAC}-{XYZ}"}, "firstYear": {"2026/2027"}, "currency": {"XAF"}, "timeZone": {"Africa/Douala"}}, 422, "")
	step("/setup/ids", url.Values{"matriculeFormat": {"HU{YY}-{FAC}-{SEQ:4}"}, "firstYear": {"2026/2027"}, "currency": {"XAF"}, "timeZone": {"Africa/Douala"}}, 303, "/setup/modules")

	// 5 · Modules: a group needs the ones before it
	if body := step("/setup/modules", url.Values{"groups": {"academics", "money"}}, 422, ""); !strings.Contains(body, "Money needs Students") {
		t.Fatal("group needs not explained")
	}
	step("/setup/modules", url.Values{"groups": {"academics", "students", "money", "staff", "reports"}}, 303, "/setup/review")

	// 6 · Review: the missing contact email blocks finishing, and is shown
	st, body, _ := sa.get("/setup/review")
	if st != 200 || !strings.Contains(body, "Contact email is missing") || !strings.Contains(body, "Fix 1 item to finish") {
		t.Fatalf("review: %d", st)
	}
	step("/setup/review", url.Values{}, 422, "")
	step("/setup/identity", url.Values{"nameEn": {"Highlands University"}, "nameFr": {"Université des Hautes Terres"},
		"country": {"CM"}, "region": {"North-West"}, "email": {"registrar@highlands.cm"}, "phone": {"6 77 12 34 56"}}, 303, "/setup/campuses")
	step("/setup/review", url.Values{}, 303, "/setup/done")
	if st, body, _ := sa.get("/setup/done"); st != 200 || !strings.Contains(body, "Highlands University is set up") {
		t.Fatalf("done: %d", st)
	}
	if st, _, to := sa.get("/setup"); st != 303 || to != "/setup/done" {
		t.Fatalf("after finishing: %d %s", st, to)
	}

	// What it saved, through the services.
	ctx := sessionCtx(t, a, slug)
	v, err := a.Services().Institution.Get(ctx)
	p := v.Profile
	if err != nil || p.Acronym != "HU" || p.NameFR != "Université des Hautes Terres" || p.Contact.Email != "registrar@highlands.cm" ||
		p.Contact.Phone != "+237 6 77 12 34 56" || p.Motto != "Knowledge for service" || p.Region != "North-West" || p.MatriculeFormat != "HU{YY}-{FAC}-{SEQ:4}" {
		t.Fatalf("profile: %+v %v", p, err)
	}
	groups, _ := a.Services().Modules.Groups(ctx)
	for _, g := range groups {
		if want := g.ID != "halls"; g.On != want {
			t.Errorf("group %s on=%v", g.ID, g.On)
		}
	}
	prog, err := a.Services().Setup.GetProgress(ctx)
	if err != nil || prog.FinishedAt == nil || prog.FirstYear != "2026/2027" || prog.EditorID != nil {
		t.Fatalf("progress: %+v %v", prog, err)
	}
}

// sessionCtx runs services as the school's system administrator.
func sessionCtx(t *testing.T, a *App, slug string) context.Context {
	ctx := tenancy.With(context.Background(), tenantBySlug(t, a, slug))
	return withUser(ctx, seedID(slug, "user:sysadmin"), seedID(slug, "person:sysadmin"))
}

func withUser(ctx context.Context, user, person uuid.UUID) context.Context {
	ctx = actor.With(ctx, actor.Actor{UserID: user, PersonID: person, Kind: actor.KindUser, Locale: "en"})
	return access.WithCache(ctx)
}
