package config

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var durationType = reflect.TypeFor[time.Duration]()

// Load reads every variable through getenv, applies defaults and validates.
// All problems are reported together so a misconfigured deploy fails once, clearly.
func Load(getenv func(string) string) (Config, error) {
	var c Config
	var problems []string
	walk(reflect.ValueOf(&c).Elem(), func(f reflect.StructField, v reflect.Value) {
		name := f.Tag.Get("env")
		raw := strings.TrimSpace(getenv(name))
		if raw == "" {
			raw = f.Tag.Get("default")
		}
		if raw == "" {
			if f.Tag.Get("required") == "true" {
				problems = append(problems, name+" is required")
			}
			return
		}
		if err := set(v, raw); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			return
		}
		if rule, ok := strings.CutPrefix(f.Tag.Get("validate"), "oneof="); ok {
			if allowed := strings.Fields(rule); !slices.Contains(allowed, raw) {
				problems = append(problems, fmt.Sprintf("%s=%q must be one of %v", name, raw, allowed))
			}
		}
	})
	if c.Crypto.LocalMasterKey != "" && c.Env != "local" && c.Env != "test" {
		problems = append(problems, "LOCAL_MASTER_KEY is only allowed when APP_ENV is local or test")
	}
	problems = append(problems, c.Keycloak.problems(c.Env)...)
	if len(problems) > 0 {
		return c, errors.New("config: " + strings.Join(problems, "; "))
	}
	return c, nil
}

// Redacted returns NAME → value for every variable, with secrets masked.
// Used for the start-up config line in the logs.
func (c Config) Redacted() map[string]string {
	out := map[string]string{}
	walk(reflect.ValueOf(&c).Elem(), func(f reflect.StructField, v reflect.Value) {
		val := fmt.Sprint(v.Interface())
		if f.Tag.Get("secret") == "true" && !v.IsZero() {
			val = "******"
		}
		out[f.Tag.Get("env")] = val
	})
	return out
}

// UnknownAppVars lists APP_* variables in environ that Config does not define (catches typos).
func UnknownAppVars(environ []string) []string {
	known := map[string]bool{}
	var c Config
	walk(reflect.ValueOf(&c).Elem(), func(f reflect.StructField, _ reflect.Value) { known[f.Tag.Get("env")] = true })
	var unknown []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "APP_") && !known[name] {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	return unknown
}

func walk(v reflect.Value, fn func(reflect.StructField, reflect.Value)) {
	t := v.Type()
	for i := range t.NumField() {
		f, fv := t.Field(i), v.Field(i)
		if f.Type.Kind() == reflect.Struct && f.Type != durationType {
			walk(fv, fn)
			continue
		}
		if f.Tag.Get("env") != "" {
			fn(f, fv)
		}
	}
}

func set(v reflect.Value, raw string) error {
	if v.Type() == durationType {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return err
		}
		v.SetInt(int64(d))
		return nil
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(raw)
	case reflect.Int, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, 10, v.Type().Bits())
		if err != nil {
			return err
		}
		v.SetInt(n)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return err
		}
		v.SetBool(b)
	case reflect.Slice:
		parts := strings.Split(raw, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		v.Set(reflect.ValueOf(parts))
	default:
		return fmt.Errorf("unsupported config type %s", v.Type())
	}
	return nil
}

// problems checks the admin-API credentials: a client id needs its secret,
// the password grant is refused outside local/test, and a configured URL needs
// one of the two.
func (k KeycloakConfig) problems(env string) []string {
	var p []string
	if k.ClientID != "" && k.ClientSecret == "" {
		p = append(p, "KEYCLOAK_ADMIN_CLIENT_SECRET is required with KEYCLOAK_ADMIN_CLIENT_ID")
	}
	if (k.Username != "" || k.Password != "") && env != "local" && env != "test" {
		p = append(p, "KEYCLOAK_ADMIN_USERNAME/KEYCLOAK_ADMIN_PASSWORD are only allowed when APP_ENV is local or test; use KEYCLOAK_ADMIN_CLIENT_ID/KEYCLOAK_ADMIN_CLIENT_SECRET")
	}
	if k.Username != "" && k.Password == "" {
		p = append(p, "KEYCLOAK_ADMIN_PASSWORD is required with KEYCLOAK_ADMIN_USERNAME")
	}
	if k.AdminURL != "" && k.ClientID == "" && k.Username == "" {
		p = append(p, "KEYCLOAK_ADMIN_URL needs KEYCLOAK_ADMIN_CLIENT_ID/KEYCLOAK_ADMIN_CLIENT_SECRET (or, locally, KEYCLOAK_ADMIN_USERNAME/KEYCLOAK_ADMIN_PASSWORD)")
	}
	return p
}
