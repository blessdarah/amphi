package identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"unisys/internal/tenancy"
)

// fakeIssuers serves OIDC discovery + JWKS for /realms/{tenant} and signs tokens.
type fakeIssuers struct {
	srv *httptest.Server
	key *rsa.PrivateKey
}

func newFakeIssuers(t *testing.T) *fakeIssuers {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIssuers{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /realms/{tenant}/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		iss := f.srv.URL + "/realms/" + r.PathValue("tenant")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": iss, "jwks_uri": iss + "/certs", "id_token_signing_alg_values_supported": []string{"RS256"},
			"authorization_endpoint": iss + "/auth", "token_endpoint": iss + "/token",
		})
	})
	mux.HandleFunc("GET /realms/{tenant}/certs", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIssuers) token(t *testing.T, tenant, aud string, exp time.Duration, extra map[string]any) string {
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	std := jwt.Claims{Issuer: f.srv.URL + "/realms/" + tenant, Subject: "sub-123", Audience: jwt.Audience{aud},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(exp))}
	raw, err := jwt.Signed(sig).Claims(std).Claims(extra).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVerify(t *testing.T) {
	f := newFakeIssuers(t)
	v, err := NewOIDCVerifier(f.srv.URL+"/realms/{tenant}", "unisys-api")
	if err != nil {
		t.Fatal(err)
	}
	uba := tenancy.Tenant{Slug: "uba"}
	ctx := context.Background()

	c, err := v.Verify(ctx, uba, f.token(t, "uba", "unisys-api", time.Minute, map[string]any{"tenant": "uba", "locale": "fr"}))
	if err != nil || c.Subject != "sub-123" || c.Locale != "fr" {
		t.Fatalf("valid token: claims=%+v err=%v", c, err)
	}

	cases := map[string]struct {
		raw  string
		want error
	}{
		"other tenant's issuer": {f.token(t, "inst", "unisys-api", time.Minute, nil), ErrTenantMismatch},
		"tenant claim mismatch": {f.token(t, "uba", "unisys-api", time.Minute, map[string]any{"tenant": "inst"}), ErrTenantMismatch},
		"wrong audience":        {f.token(t, "uba", "someone-else", time.Minute, nil), ErrInvalidToken},
		"expired":               {f.token(t, "uba", "unisys-api", -time.Minute, nil), ErrInvalidToken},
		"garbage":               {"not.a.jwt", ErrInvalidToken},
		"foreign issuer":        {"x.eyJpc3MiOiJodHRwczovL2V2aWwuZXhhbXBsZSJ9.x", ErrInvalidToken},
	}
	for name, c := range cases {
		if _, err := v.Verify(ctx, uba, c.raw); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v want %v", name, err, c.want)
		}
	}

	// Tampered signature: change one payload character.
	good := f.token(t, "uba", "unisys-api", time.Minute, nil)
	parts := strings.Split(good, ".")
	parts[2] = strings.Repeat("A", len(parts[2]))
	if _, err := v.Verify(ctx, uba, strings.Join(parts, ".")); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("bad signature: got %v", err)
	}
}

func TestTemplateMustHaveTenant(t *testing.T) {
	if _, err := NewOIDCVerifier("https://auth.example/realms/uba", "a"); err == nil {
		t.Fatal("want error")
	}
}
