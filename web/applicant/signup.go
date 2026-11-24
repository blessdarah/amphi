package applicant

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/actor"
	"unisys/web"
)

// AP-02 · Create account (Paper P0): the public sign-up form, posted without a session.
//
// CSRF without a session: the web session middleware refuses an unsafe request that has no
// session, so the server mounts POST /apply/signup outside it (internal/server/http.go) and this
// handler guards itself with a double-submit token: GET /apply/signup sets a random token in an
// HttpOnly, SameSite=Strict cookie (__Host-apply_csrf behind https, so a sibling subdomain can't
// plant one) and in the form; the POST must carry the same value in both, and an Origin or
// Sec-Fetch-Site header, when the browser sends one, must say the form came from this site. A
// cross-site page can neither read the cookie nor make the browser send it (Strict), so it
// can't forge the pair. Nothing is signed, so it needs no server secret and works on every
// instance behind a load balancer.

const signUpField = "_signup"

func (h *handlers) signUpCookie() string {
	if h.d.Secure {
		return "__Host-apply_csrf"
	}
	return "apply_csrf"
}

// signUpToken is this browser's token, set as a cookie if it has none yet.
func (h *handlers) signUpToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(h.signUpCookie()); err == nil && len(c.Value) >= 32 {
		return c.Value
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{Name: h.signUpCookie(), Value: tok, Path: "/", MaxAge: int((2 * time.Hour).Seconds()),
		HttpOnly: true, Secure: h.d.Secure, SameSite: http.SameSiteStrictMode})
	return tok
}

// sameSite: the browser didn't say the form came from somewhere else.
func (h *handlers) sameSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	scheme := "http://"
	if h.d.Secure {
		scheme = "https://"
	}
	return o == scheme+r.Host
}

// signUpAllowed checks the double-submit token and where the form came from.
func (h *handlers) signUpAllowed(r *http.Request) bool {
	c, err := r.Cookie(h.signUpCookie())
	if err != nil || len(c.Value) < 32 || !h.sameSite(r) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.PostFormValue(signUpField))) == 1
}

// signUpPage is the form, its values and what's wrong with them.
type signUpPage struct {
	Frame                  frameData
	Token                  string
	Intake                 string // the intake id they came from, kept for after the email
	For                    *intakeCard
	FamilyName, GivenNames string
	Email, Phone, Birth    string
	Locale                 string
	Errors                 map[string]string
	Problem                string // the whole form failed (the identity provider is down, the form expired)
	EmailTaken             bool   // offer to sign in instead
}

func (h *handlers) signUpForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := actor.From(r.Context()); ok { // already signed in: the landing page sorts them out
		redirect(w, r, "/apply")
		return
	}
	v := web.NewView(r, "web.apply.signup.title")
	p := signUpPage{Token: h.signUpToken(w, r), Intake: r.URL.Query().Get("intake"), Locale: v.Locale}
	p.For = h.intakeFor(r, v, p.Intake)
	web.Render(w, r, http.StatusOK, v, signUpView(v, p))
}

// intakeFor is the open intake the form was started from, if any.
func (h *handlers) intakeFor(r *http.Request, v web.View, id string) *intakeCard {
	want, err := uuid.Parse(id)
	if err != nil {
		return nil
	}
	list, err := h.d.Admissions.OpenIntakes(r.Context())
	if err != nil {
		return nil
	}
	today := h.today(r)
	for _, in := range list {
		if in.ID == want {
			c := cardOf(v, in, today)
			return &c
		}
	}
	return nil
}

func (h *handlers) signUp(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.apply.signup.title")
	_ = r.ParseForm()
	p := signUpPage{Intake: r.PostFormValue("intake"), FamilyName: r.PostFormValue("familyName"), GivenNames: r.PostFormValue("givenNames"),
		Email: r.PostFormValue("email"), Phone: r.PostFormValue("phone"), Birth: r.PostFormValue("dateOfBirth"), Locale: r.PostFormValue("locale"),
		Errors: map[string]string{}}
	p.For = h.intakeFor(r, v, p.Intake)
	if !h.signUpAllowed(r) {
		p.Token, p.Problem = h.signUpToken(w, r), v.T("web.apply.signup.expired")
		web.Render(w, r, http.StatusForbidden, v, signUpView(v, p))
		return
	}
	p.Token = h.signUpToken(w, r)
	in := admission.SignUpInput{FamilyName: p.FamilyName, GivenNames: p.GivenNames, Email: p.Email, Phone: p.Phone, Locale: p.Locale}
	if s := strings.TrimSpace(p.Birth); s != "" {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil || d.After(time.Now()) {
			p.Errors["dateOfBirth"] = v.T("web.apply.invalid.dateOfBirth")
			web.Render(w, r, http.StatusUnprocessableEntity, v, signUpView(v, p))
			return
		}
		in.DateOfBirth = &d
	}
	out, err := h.d.Admissions.SignUp(r.Context(), in)
	switch {
	case err == nil:
		// the language they wrote in follows them until they sign in
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: out.Applicant.Locale, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: h.d.Secure, SameSite: http.SameSiteLaxMode})
		sent := "sent"
		if !out.InviteSent {
			sent = "failed"
		}
		redirect(w, r, "/apply/signup/sent?invite="+sent)
		return
	case errors.Is(err, admission.ErrEmailTaken):
		p.Errors["email"], p.EmailTaken = message(v, err), true
	case fieldOf(err) != "":
		f := fieldOf(err)
		p.Errors[f] = message(v, err)
	default:
		p.Problem = message(v, err) // the identity provider is down: the core says so
	}
	web.Render(w, r, statusOf(err), v, signUpView(v, p))
}

func (h *handlers) signUpSent(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.apply.sent.title")
	web.Render(w, r, http.StatusOK, v, sentView(v, frameData{}, r.URL.Query().Get("invite") != "failed"))
}

// languageLink is EN | FR for someone not signed in: a cookie, then back to the page.
func (h *handlers) languageLink(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang == "en" || lang == "fr" {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: lang, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: h.d.Secure, SameSite: http.SameSiteLaxMode})
	}
	http.Redirect(w, r, safeApply(r.URL.Query().Get("next")), http.StatusSeeOther)
}

// language is EN | FR signed in: saved on the account, as in the student app.
func (h *handlers) language(w http.ResponseWriter, r *http.Request) {
	lang := r.FormValue("lang")
	if lang != "en" && lang != "fr" {
		lang = ""
	}
	_, _ = h.d.Me.SetLocale(r.Context(), lang)
	if lang != "" {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: lang, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: h.d.Secure, SameSite: http.SameSiteLaxMode})
	}
	http.Redirect(w, r, safeApply(r.FormValue("next")), http.StatusSeeOther)
}

// safeApply keeps a return path inside the portal.
func safeApply(next string) string {
	next = web.SafePath(next, "/apply")
	if next != "/apply" && !strings.HasPrefix(next, "/apply/") && !strings.HasPrefix(next, "/apply?") {
		return "/apply"
	}
	return next
}
