package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// syncLogins adds the seeded logins the running Keycloak doesn't have yet, so a login added to
// the seed (superadmin, say) can sign in without recreating the idp container, which would drop
// the users invited since. Realm files only load when a realm is first created.
//
// Each login gets the seed's dev password and the seed's id: the seeded user's oidc_subject is
// that id, and integration tests sign in with it. Keycloak's create-user call ignores a given id,
// so this uses its partial import, which keeps it. A login Keycloak already has under another id
// is reported; with fixIDs it is deleted and imported again with the seed's id.
// Local and test only, like the rest of devtool.
func syncLogins(ctx context.Context, getenv func(string) string, fixIDs bool) error {
	base := strings.TrimRight(getenv("KEYCLOAK_ADMIN_URL"), "/")
	if base == "" {
		return errors.New("KEYCLOAK_ADMIN_URL is not set")
	}
	adminRealm := getenv("KEYCLOAK_ADMIN_REALM")
	if adminRealm == "" {
		adminRealm = "master"
	}
	kc := &kcAdmin{base: base, http: &http.Client{Timeout: 15 * time.Second}}
	if err := kc.login(ctx, adminRealm, getenv("KEYCLOAK_ADMIN_USERNAME"), getenv("KEYCLOAK_ADMIN_PASSWORD")); err != nil {
		return err
	}
	for _, t := range tenants {
		for _, l := range t.Logins {
			want := id(t.Slug, "user:"+l.Username).String()
			got, err := kc.userID(ctx, t.Slug, l.Username)
			if errors.Is(err, errNoRealm) {
				fmt.Printf("  %-6s realm not in Keycloak: skipped\n", t.Slug)
				break
			}
			if err != nil {
				return err
			}
			switch {
			case got == want:
				continue
			case got != "" && !fixIDs:
				fmt.Printf("  %-6s %-12s has Keycloak id %s, not the seed's %s: sign-in won't find the user (rerun with --fix-ids)\n",
					t.Slug, l.Username, got, want)
				continue
			case got != "":
				if err := kc.deleteUser(ctx, t.Slug, got); err != nil {
					return fmt.Errorf("%s/%s: %w", t.Slug, l.Username, err)
				}
			}
			if err := kc.importUser(ctx, t.Slug, want, l.Username); err != nil {
				return fmt.Errorf("%s/%s: %w", t.Slug, l.Username, err)
			}
			if got, err = kc.userID(ctx, t.Slug, l.Username); err != nil || got != want {
				return fmt.Errorf("%s/%s: imported as %q, want %s: %v", t.Slug, l.Username, got, want, err)
			}
			fmt.Printf("  %-6s %-12s added to Keycloak\n", t.Slug, l.Username)
		}
	}
	return nil
}

var errNoRealm = errors.New("keycloak: no such realm")

type kcAdmin struct {
	base  string
	http  *http.Client
	token string
}

func (k *kcAdmin) login(ctx context.Context, realm, user, pass string) error {
	if user == "" {
		return errors.New("KEYCLOAK_ADMIN_USERNAME is not set")
	}
	form := url.Values{"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {user}, "password": {pass}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.base+"/realms/"+url.PathEscape(realm)+"/protocol/openid-connect/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tr struct {
		AccessToken string `json:"access_token"`
	}
	if err := k.send(req, http.StatusOK, &tr); err != nil {
		return fmt.Errorf("keycloak admin sign-in: %w", err)
	}
	k.token = tr.AccessToken
	return nil
}

// userID is the id of the realm's user with this username, or "" when there is none.
func (k *kcAdmin) userID(ctx context.Context, realm, username string) (string, error) {
	q := url.Values{"username": {username}, "exact": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.base+"/admin/realms/"+url.PathEscape(realm)+"/users?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	var us []struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	if err := k.send(req, http.StatusOK, &us); err != nil {
		var se statusErr
		if errors.As(err, &se) && se.status == http.StatusNotFound {
			return "", errNoRealm
		}
		return "", err
	}
	for _, u := range us {
		if strings.EqualFold(u.Username, username) {
			return u.ID, nil
		}
	}
	return "", nil
}

// importUser adds one user through the realm's partial import, which keeps the given id.
func (k *kcAdmin) importUser(ctx context.Context, realm, userID, username string) error {
	body, _ := json.Marshal(map[string]any{
		"ifResourceExists": "SKIP",
		"users": []map[string]any{{
			"id": userID, "username": username, "enabled": true,
			"email": username + "@" + realm + ".localhost", "emailVerified": true,
			"firstName": username, "lastName": realm,
			"credentials": []map[string]any{{"type": "password", "value": "password", "temporary": false}},
		}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.base+"/admin/realms/"+url.PathEscape(realm)+"/partialImport", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return k.send(req, http.StatusOK, nil)
}

func (k *kcAdmin) deleteUser(ctx context.Context, realm, userID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, k.base+"/admin/realms/"+url.PathEscape(realm)+"/users/"+url.PathEscape(userID), nil)
	if err != nil {
		return err
	}
	return k.send(req, http.StatusNoContent, nil)
}

type statusErr struct {
	status int
	body   string
}

func (e statusErr) Error() string { return fmt.Sprintf("keycloak: status %d: %s", e.status, e.body) }

func (k *kcAdmin) send(req *http.Request, want int, out any) error {
	if k.token != "" {
		req.Header.Set("Authorization", "Bearer "+k.token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := k.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != want {
		return statusErr{status: resp.StatusCode, body: strings.TrimSpace(string(b))}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}
