package applicant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
	"unisys/web"
	c "unisys/web/components"
)

func view(locale string) web.View {
	r := httptest.NewRequest(http.MethodGet, "/apply", nil)
	ctx := tenancy.With(r.Context(), tenancy.Tenant{Slug: "uba", Locale: "en", Modules: []string{"M05"}})
	return web.NewView(r.WithContext(i18n.WithLocale(ctx, locale)), "web.apply.landing.title")
}

func html(t *testing.T, f func(*strings.Builder) error) string {
	t.Helper()
	var b strings.Builder
	if err := f(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The portal is off where M05 isn't, and its pages need no session where they are public.
func TestModuleGate(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/apply/signup", nil)
	req = req.WithContext(tenancy.With(req.Context(), tenancy.Tenant{Slug: "uba", Locale: "en"}))
	rec := httptest.NewRecorder()
	web.Routes(web.Deps{Version: "test"}, Pages(Deps{})).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("M05 off: %d", rec.Code)
	}
}

// The sign-up form: a double-submit token in an HttpOnly, SameSite=Strict cookie and the form.
func TestSignUpToken(t *testing.T) {
	h := &handlers{d: Deps{Secure: true}}
	rec := httptest.NewRecorder()
	tok := h.signUpToken(rec, httptest.NewRequest(http.MethodGet, "/apply/signup", nil))
	ck := rec.Result().Cookies()
	if len(ck) != 1 || ck[0].Name != "__Host-apply_csrf" || !ck[0].HttpOnly || !ck[0].Secure || ck[0].SameSite != http.SameSiteStrictMode ||
		ck[0].Path != "/" || ck[0].Value != tok || len(tok) < 32 {
		t.Fatalf("cookie: %+v", ck)
	}
	post := func(cookie, field, origin, site string) bool {
		r := httptest.NewRequest(http.MethodPost, "https://uba.example.org/apply/signup", strings.NewReader(url.Values{"_signup": {field}}.Encode()))
		r.Host = "uba.example.org"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-apply_csrf", Value: cookie})
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		return h.signUpAllowed(r)
	}
	if !post(tok, tok, "https://uba.example.org", "same-origin") || !post(tok, tok, "", "") {
		t.Fatal("same site refused")
	}
	for name, ok := range map[string]bool{
		"no cookie":      post("", tok, "", ""),
		"wrong field":    post(tok, tok+"x", "", ""),
		"other origin":   post(tok, tok, "https://evil.example", ""),
		"cross site":     post(tok, tok, "", "cross-site"),
		"sibling school": post(tok, tok, "https://other.example.org", "same-site"),
	} {
		if ok {
			t.Errorf("%s: allowed", name)
		}
	}
}

func TestSafeApplyAndNoticeLinks(t *testing.T) {
	for in, want := range map[string]string{"/apply/notices": "/apply/notices", "//evil": "/apply", "/admin": "/apply", "/apply?x=1": "/apply?x=1", "": "/apply"} {
		if got := safeApply(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	id := uuid.NewString()
	it := notification.Item{Kind: "admission_admitted", Link: notification.Link{Screen: notification.ScreenApplication, Params: map[string]string{"applicationId": id}}}
	if got := noticeHref(it); got != "/apply/applications/"+id+"/decision" {
		t.Fatal(got)
	}
	it.Kind = "admission_needs_info"
	if got := noticeHref(it); got != "/apply/applications/"+id {
		t.Fatal(got)
	}
	if got := noticeHref(notification.Item{}); got != "/apply/notices" {
		t.Fatal(got)
	}
}

func TestPagesRenderInBothLanguages(t *testing.T) {
	card := intakeCard{ID: uuid.NewString(), Name: "2026/27 Main intake", Code: "INT-2627-MAIN", Closes: "14 Aug 2026", DaysLeft: "30 days left",
		FormFee: "10,000 XAF", AcceptFee: "50,000 XAF", MaxChoices: "3", Programmes: []programmeRow{{Name: "BSc Computer Science", Code: "BSC-CSC", Places: "60 places", Route: "On file"}},
		Documents: []docRow{{Label: "Birth certificate", Required: true}}, Dates: []dateRow{{"Opens", "1 Jun", ""}, {"Closes", "14 Aug", "30 days left"}, {"Decisions", "4 Sep", ""}, {"Accept", "18 Sep", ""}}}
	for _, loc := range []string{"en", "fr"} {
		v := view(loc)
		got := html(t, func(b *strings.Builder) error {
			return landingView(v, landingPage{Intakes: []intakeCard{card}}).Render(context.Background(), b)
		})
		want := map[string]string{"en": "Applications are open.", "fr": "Les candidatures sont ouvertes."}[loc]
		if !strings.Contains(got, want) || !strings.Contains(got, "BSC-CSC") || !strings.Contains(got, `href="/apply/signup?intake=`+card.ID+`"`) ||
			!strings.Contains(got, "/apply/language?lang=fr") {
			t.Fatalf("%s landing: %s", loc, got)
		}
		got = html(t, func(b *strings.Builder) error {
			return signUpView(v, signUpPage{Token: "tok", Errors: map[string]string{"email": "taken"}, EmailTaken: true}).Render(context.Background(), b)
		})
		if !strings.Contains(got, `name="_signup" value="tok"`) || !strings.Contains(got, "taken") {
			t.Fatalf("%s sign-up: %s", loc, got)
		}
		p := formPage{App: appHead{ID: "a", Number: "APP-2026-00001", Version: 3}, Step: "choices", MaxChoices: 3,
			Steps:   []c.Step{{Number: 1, Title: "x", State: c.StepDone}},
			Choices: []choiceRow{{Rank: 1, Name: "CS", First: true}, {Rank: 2, Name: "Maths", Last: true}}, Options: []c.Option{{Value: "p", Label: "Physics"}}}
		got = html(t, func(b *strings.Builder) error { return stepView(v, p).Render(context.Background(), b) })
		if !strings.Contains(got, `value="down:0"`) || !strings.Contains(got, `value="up:1"`) || !strings.Contains(got, `name="version" value="3"`) {
			t.Fatalf("%s choices: %s", loc, got)
		}
	}
}
