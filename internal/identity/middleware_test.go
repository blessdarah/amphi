package identity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/platform/actor"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

type fakeVerifier map[string]error

func (f fakeVerifier) Verify(_ context.Context, _ tenancy.Tenant, raw string) (Claims, error) {
	if err, ok := f[raw]; ok && err != nil {
		return Claims{}, err
	}
	return Claims{Subject: raw}, nil
}

type fakeTx struct{}

func (fakeTx) ReadTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
func (fakeTx) Tx(ctx context.Context, fn func(context.Context) error) error     { return fn(ctx) }

type fakeUsers map[string]User

func (f fakeUsers) Activate(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (f fakeUsers) BySubject(_ context.Context, _ uuid.UUID, sub string) (User, error) {
	if u, ok := f[sub]; ok {
		return u, nil
	}
	return User{}, ErrNoAccount
}

func TestMiddleware(t *testing.T) {
	alice := User{ID: uuid.New(), PersonID: uuid.New(), Locale: "fr"}
	mw := Middleware(
		fakeVerifier{"bad": ErrInvalidToken, "other-tenant": ErrTenantMismatch},
		fakeTx{}, fakeUsers{"alice": alice})

	var got actor.Actor
	var gotLocale string
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = actor.From(r.Context())
		gotLocale = i18n.LocaleFrom(r.Context())
	}))

	for auth, want := range map[string]int{
		"":                    401,
		"Basic abc":           401,
		"Bearer bad":          401,
		"Bearer other-tenant": 403,
		"Bearer stranger":     403,
		"Bearer alice":        200,
	} {
		req := httptest.NewRequest("GET", "/v1/me/fees", nil)
		req = req.WithContext(tenancy.With(req.Context(), tenancy.Tenant{ID: uuid.New(), Slug: "uba"}))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%q: got %d want %d", auth, rec.Code, want)
		}
	}
	if got.UserID != alice.ID || got.PersonID != alice.PersonID || got.Kind != actor.KindUser {
		t.Fatalf("actor not set: %+v", got)
	}
	if gotLocale != "fr" {
		t.Fatalf("user locale not applied: %q", gotLocale)
	}
}

func TestMiddlewareNeedsTenant(t *testing.T) {
	h := Middleware(fakeVerifier{}, fakeTx{}, fakeUsers{})(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v1/me", nil)
	req.Header.Set("Authorization", "Bearer alice")
	h.ServeHTTP(rec, req)
	if rec.Code != 500 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/setup": "/setup", "/setup?x=1": "/setup?x=1", "": "/", "setup": "/",
		"//evil.example": "/", "/\\evil.example": "/", "https://evil.example": "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
