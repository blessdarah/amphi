// Package i18n resolves message keys (error codes, gate reasons) to EN/FR text.
// Catalogues live in en.json / fr.json; a start-up check asserts every key exists in both.
package i18n

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	EN      = "en"
	FR      = "fr"
	Default = EN
)

var Supported = []string{EN, FR}

//go:embed catalogue/*.json
var files embed.FS

var catalogues = mustLoad()

func mustLoad() map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, loc := range Supported {
		b, err := files.ReadFile("catalogue/" + loc + ".json")
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(fmt.Sprintf("i18n: %s.json: %v", loc, err))
		}
		out[loc] = m
	}
	return out
}

// T returns the message for key in locale, falling back to the default locale, then the key itself.
func T(locale, key string) string {
	if s, ok := catalogues[locale][key]; ok {
		return s
	}
	if s, ok := catalogues[Default][key]; ok {
		return s
	}
	return key
}

// Missing returns "locale:key" for every key absent from any supported catalogue.
func Missing(keys []string) []string {
	var miss []string
	for _, k := range keys {
		for _, loc := range Supported {
			if _, ok := catalogues[loc][k]; !ok {
				miss = append(miss, loc+":"+k)
			}
		}
	}
	return miss
}

// Match picks the best supported locale from an Accept-Language header.
func Match(acceptLanguage string) string {
	for part := range strings.SplitSeq(acceptLanguage, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(strings.ToLower(tag), "-")
		for _, s := range Supported {
			if base == s {
				return s
			}
		}
	}
	return ""
}

type localeKey struct{}

func WithLocale(ctx context.Context, l string) context.Context {
	return context.WithValue(ctx, localeKey{}, l)
}

func LocaleFrom(ctx context.Context) string {
	if l, ok := ctx.Value(localeKey{}).(string); ok && l != "" {
		return l
	}
	return Default
}
