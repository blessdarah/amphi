package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadMissingRequired(t *testing.T) {
	_, err := Load(env(nil))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("want DATABASE_URL error, got %v", err)
	}
}

func TestLoadDefaultsAndValidation(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x", "OIDC_ISSUER_TEMPLATE": "https://auth/{tenant}", "HTTP_TRUSTED_PROXIES": "10.0.0.1, 10.0.0.2"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != ":8080" || c.HTTP.ShutdownGrace != 25*time.Second || c.DB.MaxConns != 20 {
		t.Fatalf("defaults not applied: %+v", c.HTTP)
	}
	if len(c.HTTP.TrustedProxies) != 2 || c.HTTP.TrustedProxies[1] != "10.0.0.2" {
		t.Fatalf("slice parse: %v", c.HTTP.TrustedProxies)
	}
	if _, err := Load(env(map[string]string{"DATABASE_URL": "x", "OIDC_ISSUER_TEMPLATE": "https://auth/{tenant}", "APP_ENV": "prod"})); err == nil {
		t.Fatal("want oneof error for APP_ENV=prod")
	}
}

func TestRedactedMasksSecrets(t *testing.T) {
	c, _ := Load(env(map[string]string{"DATABASE_URL": "postgres://user:pw@h/db", "OIDC_ISSUER_TEMPLATE": "https://auth/{tenant}"}))
	if got := c.Redacted()["DATABASE_URL"]; got != "******" {
		t.Fatalf("secret leaked: %q", got)
	}
}

func TestUnknownAppVars(t *testing.T) {
	got := UnknownAppVars([]string{"APP_ENV=local", "APP_ENVV=x", "PATH=/bin"})
	if len(got) != 1 || got[0] != "APP_ENVV" {
		t.Fatalf("got %v", got)
	}
}
