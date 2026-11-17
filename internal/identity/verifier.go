// Package identity turns a bearer token into an actor (ADR-006).
// Authentication is delegated to a per-tenant OIDC issuer; this package only
// verifies tokens and maps the token subject to the tenant's users row.
package identity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"

	"unisys/internal/tenancy"
)

var (
	// ErrInvalidToken: missing, malformed, expired, wrong audience or bad signature → 401.
	ErrInvalidToken = errors.New("identity: invalid token")
	// ErrTenantMismatch: a valid-looking token from another tenant's issuer → 403.
	ErrTenantMismatch = errors.New("identity: token belongs to another tenant")
)

// Claims are the verified claims the platform uses.
type Claims struct {
	Subject string
	Issuer  string
	Locale  string
}

// Verifier verifies a raw bearer token for the tenant of the request.
type Verifier interface {
	Verify(ctx context.Context, t tenancy.Tenant, raw string) (Claims, error)
}

// OIDCVerifier resolves one issuer per tenant from a template such as
// "https://auth.unisys.cm/realms/{tenant}" and caches its discovery document and keys.
type OIDCVerifier struct {
	template string
	audience string

	mu        sync.Mutex
	verifiers map[string]*oidc.IDTokenVerifier
}

func NewOIDCVerifier(issuerTemplate, audience string) (*OIDCVerifier, error) {
	if !strings.Contains(issuerTemplate, "{tenant}") {
		return nil, fmt.Errorf("identity: OIDC_ISSUER_TEMPLATE %q must contain {tenant}", issuerTemplate)
	}
	return &OIDCVerifier{template: issuerTemplate, audience: audience, verifiers: map[string]*oidc.IDTokenVerifier{}}, nil
}

// IssuerFor returns the tenant's issuer URL.
func (v *OIDCVerifier) IssuerFor(slug string) string {
	return strings.ReplaceAll(v.template, "{tenant}", slug)
}

func (v *OIDCVerifier) Verify(ctx context.Context, t tenancy.Tenant, raw string) (Claims, error) {
	want := v.IssuerFor(t.Slug)

	// Tell "another tenant's token" (403) apart from "bad token" (401) before verifying:
	// the issuer claim is unverified here and only used to choose the error.
	if iss, err := unverifiedIssuer(raw); err != nil {
		return Claims{}, ErrInvalidToken
	} else if iss != want {
		if v.isTenantIssuer(iss) {
			return Claims{}, ErrTenantMismatch
		}
		return Claims{}, ErrInvalidToken
	}

	ver, err := v.verifierFor(ctx, want)
	if err != nil {
		return Claims{}, err // issuer unreachable: infrastructure error, not the caller's fault
	}
	tok, err := ver.Verify(ctx, raw)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	var extra struct {
		Tenant string `json:"tenant"`
		Locale string `json:"locale"`
	}
	if err := tok.Claims(&extra); err != nil {
		return Claims{}, ErrInvalidToken
	}
	// Defence in depth: when the issuer adds a tenant claim, it must match the host.
	if extra.Tenant != "" && extra.Tenant != t.Slug {
		return Claims{}, ErrTenantMismatch
	}
	return Claims{Subject: tok.Subject, Issuer: tok.Issuer, Locale: extra.Locale}, nil
}

func (v *OIDCVerifier) verifierFor(ctx context.Context, issuer string) (*oidc.IDTokenVerifier, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if ver, ok := v.verifiers[issuer]; ok {
		return ver, nil
	}
	// Discovery uses a background context so a cancelled request doesn't poison the key cache.
	p, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), nil), issuer)
	if err != nil {
		return nil, fmt.Errorf("identity: discovery for %s: %w", issuer, err)
	}
	ver := p.Verifier(&oidc.Config{ClientID: v.audience})
	v.verifiers[issuer] = ver
	return ver, nil
}

// isTenantIssuer reports whether iss has the shape of some tenant's issuer.
func (v *OIDCVerifier) isTenantIssuer(iss string) bool {
	prefix, suffix, _ := strings.Cut(v.template, "{tenant}")
	if !strings.HasPrefix(iss, prefix) || !strings.HasSuffix(iss, suffix) {
		return false
	}
	slug := strings.TrimSuffix(strings.TrimPrefix(iss, prefix), suffix)
	return slug != "" && !strings.ContainsAny(slug, "/?#")
}

func unverifiedIssuer(raw string) (string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", ErrInvalidToken
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalidToken
	}
	var c struct {
		Iss string `json:"iss"`
	}
	if err := json.Unmarshal(b, &c); err != nil || c.Iss == "" {
		return "", ErrInvalidToken
	}
	return c.Iss, nil
}
