// Package keycloak is a small client for the Keycloak admin REST API, used to
// provision staff accounts in a tenant's realm (realm name = tenant slug) and
// to send them the time-limited "set your password" email (ADR-006: the app
// never sees passwords).
//
// The client authenticates itself with the client-credentials grant when a
// client id and secret are configured, otherwise (local/test only, enforced by
// config.Load) with the password grant on the admin-cli client. The access
// token is cached until shortly before it expires and refreshed once when the
// admin API answers 401. Secrets and tokens are never logged or put in errors.
package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"unisys/internal/platform/config"
)

var (
	// ErrConflict: Keycloak answered 409 (username or email already exists in the realm).
	ErrConflict = errors.New("keycloak: username or email already exists")
	// ErrNotFound: the realm or user does not exist (404).
	ErrNotFound = errors.New("keycloak: not found")
	// ErrNotConfigured: KEYCLOAK_ADMIN_URL is empty.
	ErrNotConfigured = errors.New("keycloak: admin API not configured")
)

// StatusError is an unexpected HTTP status from Keycloak.
type StatusError struct {
	Op     string // e.g. "create user"
	Status int
	Body   string // short excerpt of the response body
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("keycloak: %s: unexpected status %d", e.Op, e.Status)
	}
	return fmt.Sprintf("keycloak: %s: unexpected status %d: %s", e.Op, e.Status, e.Body)
}

// User is the part of a Keycloak user the app manages.
type User struct {
	Username  string
	Email     string
	FirstName string
	LastName  string
	Locale    string // e.g. "en", "fr"; stored as the "locale" attribute
}

// Client talks to the admin API. It is safe for concurrent use.
type Client struct {
	base   string // e.g. http://localhost:8081, no trailing slash
	cfg    config.KeycloakConfig
	http   *http.Client
	now    func() time.Time
	mu     sync.Mutex
	token  string
	expiry time.Time
}

const defaultTimeout = 15 * time.Second

// New builds a client. A nil httpClient gets one with a 15 s timeout.
func New(cfg config.KeycloakConfig, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultTimeout}
	}
	if cfg.AdminRealm == "" {
		cfg.AdminRealm = "master"
	}
	return &Client{base: strings.TrimRight(cfg.AdminURL, "/"), cfg: cfg, http: httpClient, now: time.Now}
}

// CreateUser creates an enabled user with an unverified email and returns its id.
func (c *Client) CreateUser(ctx context.Context, realm string, u User) (string, error) {
	rep := map[string]any{
		"username": u.Username, "email": u.Email, "firstName": u.FirstName, "lastName": u.LastName,
		"enabled": true, "emailVerified": false,
	}
	if u.Locale != "" {
		rep["attributes"] = map[string][]string{"locale": {u.Locale}}
	}
	resp, err := c.do(ctx, http.MethodPost, userPath(realm, ""), nil, rep)
	if err != nil {
		return "", err
	}
	defer drain(resp)
	switch resp.StatusCode {
	case http.StatusCreated:
		loc := resp.Header.Get("Location")
		id := path.Base(loc)
		if loc == "" || id == "." || id == "/" {
			return "", errors.New("keycloak: create user: no Location header in response")
		}
		return id, nil
	case http.StatusConflict:
		return "", ErrConflict
	case http.StatusNotFound:
		return "", ErrNotFound
	}
	return "", statusError("create user", resp)
}

// SendActionsEmail emails the user a link to perform actions (e.g.
// UPDATE_PASSWORD, VERIFY_EMAIL), valid for lifespan (Keycloak's default when <= 0).
func (c *Client) SendActionsEmail(ctx context.Context, realm, id string, actions []string, lifespan time.Duration) error {
	return c.SendActionsEmailWithRedirect(ctx, realm, id, actions, lifespan, "", "")
}

// SendActionsEmailWithRedirect is SendActionsEmail with Keycloak's optional
// client_id and redirect_uri: after the actions the user is sent to redirectURI,
// which must be a valid redirect URI of clientID. Empty values are omitted.
func (c *Client) SendActionsEmailWithRedirect(ctx context.Context, realm, id string, actions []string, lifespan time.Duration, clientID, redirectURI string) error {
	q := url.Values{}
	if lifespan > 0 {
		q.Set("lifespan", strconv.FormatInt(int64(lifespan.Round(time.Second)/time.Second), 10))
	}
	if clientID != "" {
		q.Set("client_id", clientID)
	}
	if redirectURI != "" {
		q.Set("redirect_uri", redirectURI)
	}
	if actions == nil {
		actions = []string{}
	}
	resp, err := c.do(ctx, http.MethodPut, userPath(realm, id)+"/execute-actions-email", q, actions)
	if err != nil {
		return err
	}
	defer drain(resp)
	return expectNoContent("send actions email", resp)
}

// UpdateUser sets names, email and locale (an empty Locale removes it; an
// empty Username keeps the current one). Other fields are preserved.
func (c *Client) UpdateUser(ctx context.Context, realm, id string, u User) error {
	rep, err := c.getUser(ctx, realm, id)
	if err != nil {
		return err
	}
	if u.Username != "" {
		rep["username"] = u.Username
	}
	if old, _ := rep["email"].(string); !strings.EqualFold(old, u.Email) {
		rep["emailVerified"] = false
	}
	rep["email"], rep["firstName"], rep["lastName"] = u.Email, u.FirstName, u.LastName
	attrs, _ := rep["attributes"].(map[string]any)
	if attrs == nil {
		attrs = map[string]any{}
	}
	if u.Locale != "" {
		attrs["locale"] = []string{u.Locale}
	} else {
		delete(attrs, "locale")
	}
	rep["attributes"] = attrs
	return c.putUser(ctx, "update user", realm, id, rep)
}

// SetEnabled enables or disables the user (a disabled user cannot sign in).
func (c *Client) SetEnabled(ctx context.Context, realm, id string, enabled bool) error {
	rep, err := c.getUser(ctx, realm, id)
	if err != nil {
		return err
	}
	rep["enabled"] = enabled
	return c.putUser(ctx, "set enabled", realm, id, rep)
}

// DeleteUser removes the user. A user that does not exist is not an error.
func (c *Client) DeleteUser(ctx context.Context, realm, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, userPath(realm, id), nil, nil)
	if err != nil {
		return err
	}
	defer drain(resp)
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return expectNoContent("delete user", resp)
}

// getUser fetches the full representation so a PUT does not drop fields
// (with Keycloak's user profile, omitted attributes may be cleared).
func (c *Client) getUser(ctx context.Context, realm, id string) (map[string]any, error) {
	resp, err := c.do(ctx, http.MethodGet, userPath(realm, id), nil, nil)
	if err != nil {
		return nil, err
	}
	defer drain(resp)
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrNotFound
	default:
		return nil, statusError("get user", resp)
	}
	var rep map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		return nil, fmt.Errorf("keycloak: get user: decode: %w", err)
	}
	return rep, nil
}

func (c *Client) putUser(ctx context.Context, op, realm, id string, rep map[string]any) error {
	resp, err := c.do(ctx, http.MethodPut, userPath(realm, id), nil, rep)
	if err != nil {
		return err
	}
	defer drain(resp)
	return expectNoContent(op, resp)
}

func userPath(realm, id string) string {
	p := "/admin/realms/" + url.PathEscape(realm) + "/users"
	if id != "" {
		p += "/" + url.PathEscape(id)
	}
	return p
}

// do sends an authenticated admin request with an optional JSON body. On 401
// it drops the cached token and retries once with a fresh one.
func (c *Client) do(ctx context.Context, method, p string, q url.Values, body any) (*http.Response, error) {
	if c.base == "" {
		return nil, ErrNotConfigured
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("keycloak: encode request: %w", err)
		}
	}
	target := c.base + p
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	for attempt := 0; ; attempt++ {
		tok, err := c.accessToken(ctx)
		if err != nil {
			return nil, err
		}
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, target, rd)
		if err != nil {
			return nil, fmt.Errorf("keycloak: build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("keycloak: %s %s: %w", method, p, err)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			drain(resp)
			c.invalidate(tok)
			continue
		}
		return resp, nil
	}
}

// accessToken returns the cached token or fetches a new one.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.now().Before(c.expiry) {
		return c.token, nil
	}
	form := url.Values{}
	switch {
	case c.cfg.ClientID != "" && c.cfg.ClientSecret != "":
		form.Set("grant_type", "client_credentials")
		form.Set("client_id", c.cfg.ClientID)
		form.Set("client_secret", c.cfg.ClientSecret)
	case c.cfg.Username != "":
		form.Set("grant_type", "password")
		form.Set("client_id", "admin-cli")
		form.Set("username", c.cfg.Username)
		form.Set("password", c.cfg.Password)
	default:
		return "", errors.New("keycloak: no admin credentials configured")
	}
	endpoint := c.base + "/realms/" + url.PathEscape(c.cfg.AdminRealm) + "/protocol/openid-connect/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("keycloak: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("keycloak: token request: %w", err)
	}
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		return "", statusError("token", resp)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return "", fmt.Errorf("keycloak: token: decode: %w", err)
	}
	if tr.AccessToken == "" {
		return "", errors.New("keycloak: token: empty access_token")
	}
	life := time.Duration(tr.ExpiresIn) * time.Second
	margin := min(30*time.Second, life/2) // refresh shortly before it expires
	c.token, c.expiry = tr.AccessToken, c.now().Add(life-margin)
	return c.token, nil
}

// invalidate drops the cached token if it is still the one that was rejected.
func (c *Client) invalidate(tok string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == tok {
		c.token, c.expiry = "", time.Time{}
	}
}

func expectNoContent(op string, resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusConflict:
		return ErrConflict
	case http.StatusNotFound:
		return ErrNotFound
	}
	return statusError(op, resp)
}

const maxExcerpt = 200

func statusError(op string, resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxExcerpt+1))
	s := string(b)
	if len(s) > maxExcerpt {
		s = s[:maxExcerpt] + "…"
	}
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	return &StatusError{Op: op, Status: resp.StatusCode, Body: s}
}

// drain lets the connection be reused.
func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}
