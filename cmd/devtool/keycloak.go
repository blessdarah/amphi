package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// writeRealms writes one Keycloak realm per tenant (realm name = tenant slug) for
// `start-dev --import-realm`. User ids equal the seeded users' oidc_subject.
func writeRealms(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, t := range tenants {
		var users []map[string]any
		for _, l := range t.Logins {
			users = append(users, map[string]any{
				"id": id(t.Slug, "user:"+l.Username).String(), "username": l.Username, "enabled": true,
				"email": l.Username + "@" + t.Slug + ".localhost", "emailVerified": true,
				"firstName": l.Username, "lastName": t.Slug,
				"credentials": []map[string]any{{"type": "password", "value": "password", "temporary": false}},
			})
		}
		realm := map[string]any{
			"realm": t.Slug, "enabled": true, "displayName": t.NameEN,
			"accessTokenLifespan": 900, "sslRequired": "none",
			"clients": []map[string]any{{
				"clientId": "unisys-dev", "name": "UniSys local dev", "publicClient": true,
				"directAccessGrantsEnabled": true, "standardFlowEnabled": true,
				"redirectUris": []string{"http://localhost:*"}, "webOrigins": []string{"+"},
				"protocolMappers": []map[string]any{
					{"name": "audience", "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
						"config": map[string]string{"included.custom.audience": "unisys-api", "access.token.claim": "true", "id.token.claim": "false"}},
					{"name": "tenant", "protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper",
						"config": map[string]string{"claim.name": "tenant", "claim.value": t.Slug, "jsonType.label": "String",
							"access.token.claim": "true", "id.token.claim": "true", "userinfo.token.claim": "true"}},
				},
			}, {
				// The web app (templ + htmx, ADR-003 §9): authorization-code flow with PKCE from
				// the server. Public locally; staging and production use a confidential client.
				"clientId": "unisys-web", "name": "UniSys web app", "publicClient": true,
				"standardFlowEnabled": true, "directAccessGrantsEnabled": false,
				// Any local port, so a second copy of the API (another port) can sign in too.
				"redirectUris": []string{"http://" + t.Slug + ".localhost:*"},
				"webOrigins":   []string{"+"},
				"attributes": map[string]string{
					"pkce.code.challenge.method": "S256",
					"post.logout.redirect.uris":  "http://" + t.Slug + ".localhost:*",
				},
				"protocolMappers": []map[string]any{
					{"name": "tenant", "protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper",
						"config": map[string]string{"claim.name": "tenant", "claim.value": t.Slug, "jsonType.label": "String",
							"access.token.claim": "true", "id.token.claim": "true", "userinfo.token.claim": "true"}},
				},
			}},
			// Lets the "locale" user attribute stick, so invite emails go out in the user's language.
			"internationalizationEnabled": true, "supportedLocales": []string{"en", "fr"}, "defaultLocale": "en",
			// Invite / actions emails go to Mailpit in docker-compose (web UI http://localhost:8025).
			"smtpServer": map[string]string{
				"host": "mailpit", "port": "1025", "from": "noreply@" + t.Slug + ".localhost",
				"fromDisplayName": t.NameEN, "auth": "false", "ssl": "false", "starttls": "false",
			},
			"users": users,
		}
		b, err := json.MarshalIndent(realm, "", "  ")
		if err != nil {
			return err
		}
		p := filepath.Join(dir, t.Slug+"-realm.json")
		if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", p)
	}
	return nil
}
