package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"

	"unisys/internal/access"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// Web sign-in for the server-rendered web app (ADR-003 §9): the authorization-code flow with
// PKCE against the school's realm, then a server-side session behind an HttpOnly cookie. The
// web app never holds an access token: once signed in, a page runs as the user, like /v1 does.
//
//	GET  /auth/login?next=/setup   → Keycloak
//	GET  /auth/callback            ← Keycloak; starts the session, back to next
//	POST /auth/logout              ends the session here and at Keycloak
//	GET  /auth/problem?code=…      rendered by the web app (no account here, disabled, …)

// Cookie names. Secure deployments use the __Host- prefix (Secure, Path=/, no Domain).
const (
	sessionCookie = "session"
	signInCookie  = "signin"
	csrfField     = "_csrf"        // form field
	csrfHeader    = "X-CSRF-Token" // htmx sends it from hx-headers on <body>
)

// WebConfig configures web sign-in.
type WebConfig struct {
	IssuerTemplate string        // as for the API: http://localhost:8081/realms/{tenant}
	ClientID       string        // unisys-web
	ClientSecret   string        // empty: a public client (PKCE only), as locally
	Secure         bool          // https: Secure cookies with the __Host- prefix
	IdleTimeout    time.Duration // a session unused this long ends; default 2h
	MaxAge         time.Duration // every session ends after this; default 12h
}

// Web handles web sign-in. Build it with NewWeb.
type Web struct {
	cfg   WebConfig
	tx    Tx
	users WebUsers
	store WebStore
	now   func() time.Time

	mu        sync.Mutex
	providers map[string]*oidc.Provider
}

// WebUsers finds accounts (implemented by Users).
type WebUsers interface {
	UserLookup
	ByID(ctx context.Context, tenantID, userID uuid.UUID) (User, error)
}

// WebStore keeps sign-ins in progress and sessions (implemented by WebSessions).
type WebStore interface {
	SaveSignIn(ctx context.Context, s SignIn) error
	TakeSignIn(ctx context.Context, stateHash []byte, now time.Time) (SignIn, error)
	SaveSession(ctx context.Context, s Session) error
	Session(ctx context.Context, idHash []byte, now time.Time, idle time.Duration) (Session, error)
	Touch(ctx context.Context, idHash []byte, now time.Time) error
	DeleteSession(ctx context.Context, idHash []byte) (Session, error)
}

func NewWeb(cfg WebConfig, tx Tx, users WebUsers, store WebStore) *Web {
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = 2 * time.Hour
	}
	if cfg.MaxAge == 0 {
		cfg.MaxAge = 12 * time.Hour
	}
	return &Web{cfg: cfg, tx: tx, users: users, store: store, now: time.Now, providers: map[string]*oidc.Provider{}}
}

func (wb *Web) cookieName(base string) string {
	if wb.cfg.Secure {
		return "__Host-" + base
	}
	return base
}

func (wb *Web) origin(r *http.Request) string {
	if wb.cfg.Secure {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func (wb *Web) provider(ctx context.Context, slug string) (*oidc.Provider, error) {
	issuer := strings.ReplaceAll(wb.cfg.IssuerTemplate, "{tenant}", slug)
	wb.mu.Lock()
	defer wb.mu.Unlock()
	if p, ok := wb.providers[issuer]; ok {
		return p, nil
	}
	p, err := oidc.NewProvider(context.WithoutCancel(ctx), issuer)
	if err != nil {
		return nil, fmt.Errorf("identity: discovery for %s: %w", issuer, err)
	}
	wb.providers[issuer] = p
	return p, nil
}

func (wb *Web) oauth(p *oidc.Provider, r *http.Request) *oauth2.Config {
	return &oauth2.Config{
		ClientID: wb.cfg.ClientID, ClientSecret: wb.cfg.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: wb.origin(r) + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile"},
	}
}

// Register adds the /auth routes to the web app's mux.
func (wb *Web) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/login", wb.login)
	mux.HandleFunc("GET /auth/callback", wb.callback)
	mux.HandleFunc("POST /auth/logout", wb.logout)
}

// SafeNext keeps a return path on this site: "/setup?step=2" yes, "//evil" or "https://…" no.
func SafeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	return next
}

func (wb *Web) login(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, ok := tenancy.From(ctx)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, err := wb.provider(ctx, t.Slug)
	if err != nil {
		wb.fail(w, r, "unavailable", err)
		return
	}
	state, nonce, verifier := random(), random(), oauth2.GenerateVerifier()
	err = wb.tx.Tx(ctx, func(ctx context.Context) error {
		return wb.store.SaveSignIn(ctx, SignIn{StateHash: hash(state), Verifier: verifier, Nonce: nonce,
			ReturnTo: SafeNext(r.URL.Query().Get("next")), ExpiresAt: wb.now().Add(10 * time.Minute)})
	})
	if err != nil {
		wb.fail(w, r, "unavailable", err)
		return
	}
	// The state is also bound to this browser, so a sign-in started elsewhere can't land here.
	http.SetCookie(w, &http.Cookie{Name: wb.cookieName(signInCookie), Value: state, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: wb.cfg.Secure, SameSite: http.SameSiteLaxMode})
	opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	if l := i18n.LocaleFrom(ctx); l != "" {
		opts = append(opts, oauth2.SetAuthURLParam("ui_locales", l))
	}
	http.Redirect(w, r, wb.oauth(p, r).AuthCodeURL(state, opts...), http.StatusFound)
}

func (wb *Web) callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, ok := tenancy.From(ctx)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	c, err := r.Cookie(wb.cookieName(signInCookie))
	http.SetCookie(w, &http.Cookie{Name: wb.cookieName(signInCookie), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: wb.cfg.Secure, SameSite: http.SameSiteLaxMode})
	if err != nil || q.Get("state") == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(q.Get("state"))) != 1 {
		wb.fail(w, r, "expired", nil)
		return
	}
	var in SignIn
	err = wb.tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		in, err = wb.store.TakeSignIn(ctx, hash(q.Get("state")), wb.now())
		return err
	})
	if errors.Is(err, ErrNotFound) {
		wb.fail(w, r, "expired", nil)
		return
	} else if err != nil {
		wb.fail(w, r, "unavailable", err)
		return
	}
	if e := q.Get("error"); e != "" { // e.g. access_denied: the user cancelled
		slog.InfoContext(ctx, "sign-in refused by the identity provider", "error", e)
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	p, err := wb.provider(ctx, t.Slug)
	if err != nil {
		wb.fail(w, r, "unavailable", err)
		return
	}
	tok, err := wb.oauth(p, r).Exchange(ctx, q.Get("code"), oauth2.VerifierOption(in.Verifier))
	if err != nil {
		wb.fail(w, r, "expired", err)
		return
	}
	rawID, _ := tok.Extra("id_token").(string)
	idt, err := p.Verifier(&oidc.Config{ClientID: wb.cfg.ClientID}).Verify(ctx, rawID)
	if err != nil || subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(in.Nonce)) != 1 {
		wb.fail(w, r, "expired", fmt.Errorf("id token: %v", err))
		return
	}
	var extra struct {
		Tenant string `json:"tenant"`
	}
	if err := idt.Claims(&extra); err != nil || (extra.Tenant != "" && extra.Tenant != t.Slug) {
		wb.fail(w, r, "expired", errors.New("id token for another tenant"))
		return
	}

	var u User
	err = wb.tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		u, err = wb.users.BySubject(ctx, t.ID, idt.Subject)
		return err
	})
	switch {
	case errors.Is(err, ErrNoAccount):
		wb.fail(w, r, "no_account", nil)
		return
	case errors.Is(err, ErrAccountDisabled):
		wb.fail(w, r, "disabled", nil)
		return
	case err != nil:
		wb.fail(w, r, "unavailable", err)
		return
	}

	token, now := random(), wb.now()
	s := Session{IDHash: hash(token), UserID: u.ID, CSRF: random(), IDToken: rawID,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(wb.cfg.MaxAge)}
	err = wb.tx.Tx(ctx, func(ctx context.Context) error {
		if u.Invited { // first sign-in after accepting the invite (A-04)
			if err := wb.users.Activate(ctx, t.ID, u.ID); err != nil {
				return err
			}
		}
		return wb.store.SaveSession(ctx, s)
	})
	if err != nil {
		wb.fail(w, r, "unavailable", err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: wb.cookieName(sessionCookie), Value: token, Path: "/",
		Expires: s.ExpiresAt, HttpOnly: true, Secure: wb.cfg.Secure, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, in.ReturnTo, http.StatusFound)
}

func (wb *Web) logout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, _ := tenancy.From(ctx)
	end := "/"
	if c, err := r.Cookie(wb.cookieName(sessionCookie)); err == nil {
		var s Session
		err := wb.tx.Tx(ctx, func(ctx context.Context) error {
			var err error
			s, err = wb.store.DeleteSession(ctx, hash(c.Value))
			return err
		})
		if err == nil && s.IDToken != "" {
			// Also end the Keycloak session, or the next "Sign in" would skip the password.
			if p, err := wb.provider(ctx, t.Slug); err == nil {
				var meta struct {
					EndSession string `json:"end_session_endpoint"`
				}
				if p.Claims(&meta) == nil && meta.EndSession != "" {
					v := url.Values{"id_token_hint": {s.IDToken}, "post_logout_redirect_uri": {wb.origin(r) + "/"}}
					end = meta.EndSession + "?" + v.Encode()
				}
			}
		}
	}
	http.SetCookie(w, &http.Cookie{Name: wb.cookieName(sessionCookie), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: wb.cfg.Secure, SameSite: http.SameSiteLaxMode})
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", end)
		return
	}
	http.Redirect(w, r, end, http.StatusSeeOther)
}

func (wb *Web) fail(w http.ResponseWriter, r *http.Request, code string, err error) {
	if err != nil {
		slog.ErrorContext(r.Context(), "web sign-in", "code", code, "err", err)
	}
	http.Redirect(w, r, "/auth/problem?code="+code, http.StatusFound)
}

type webKey int

const (
	csrfKey webKey = iota
)

// CSRF is the signed-in session's CSRF token, for forms (_csrf) and htmx (X-CSRF-Token).
func CSRF(ctx context.Context) string {
	s, _ := ctx.Value(csrfKey).(string)
	return s
}

// CSRFField and CSRFHeader name where the token goes.
const (
	CSRFField  = csrfField
	CSRFHeader = csrfHeader
)

// Session puts the signed-in user in the context, as the API's bearer middleware does, and
// refuses an unsafe request (POST, PUT, PATCH, DELETE) without a session and a matching CSRF
// token. A request without a session goes on anonymous; pages that need one redirect to sign-in.
// Order: Tenant → Locale → Session → handler.
func (wb *Web) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		unsafe := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		t, ok := tenancy.From(ctx)
		c, err := r.Cookie(wb.cookieName(sessionCookie))
		if !ok || err != nil {
			if unsafe {
				http.Error(w, "Your session has ended. Reload the page and sign in again.", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		id, now := hash(c.Value), wb.now()
		var s Session
		var u User
		err = wb.tx.ReadTx(ctx, func(ctx context.Context) error {
			var err error
			if s, err = wb.store.Session(ctx, id, now, wb.cfg.IdleTimeout); err != nil {
				return err
			}
			u, err = wb.users.ByID(ctx, t.ID, s.UserID)
			return err
		})
		if err != nil {
			if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNoAccount) && !errors.Is(err, ErrAccountDisabled) {
				slog.ErrorContext(ctx, "web session", "err", err)
				http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
				return
			}
			// Ended, expired or the account was switched off: carry on signed out.
			http.SetCookie(w, &http.Cookie{Name: wb.cookieName(sessionCookie), Value: "", Path: "/", MaxAge: -1,
				HttpOnly: true, Secure: wb.cfg.Secure, SameSite: http.SameSiteLaxMode})
			if unsafe {
				http.Error(w, "Your session has ended. Reload the page and sign in again.", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if unsafe {
			got := r.Header.Get(csrfHeader)
			if got == "" {
				got = r.PostFormValue(csrfField)
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.CSRF)) != 1 {
				http.Error(w, "This form has expired. Reload the page and try again.", http.StatusForbidden)
				return
			}
		}
		if now.Sub(s.LastSeenAt) > time.Minute { // keep the session alive, at most once a minute
			if err := wb.tx.Tx(ctx, func(ctx context.Context) error { return wb.store.Touch(ctx, id, now) }); err != nil {
				slog.WarnContext(ctx, "web session touch", "err", err)
			}
		}
		locale := i18n.LocaleFrom(ctx)
		if u.Locale != "" { // the user's own choice, as on the API
			locale = u.Locale
		}
		ctx = actor.With(ctx, actor.Actor{UserID: u.ID, PersonID: u.PersonID, Kind: actor.KindUser, Locale: locale})
		ctx = i18n.WithLocale(ctx, locale)
		ctx = access.WithCache(ctx)
		ctx = context.WithValue(ctx, csrfKey, s.CSRF)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// random is 32 random bytes, base64url.
func random() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
