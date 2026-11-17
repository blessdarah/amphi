package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"unisys/internal/platform/config"
)

// fakeKC is a minimal Keycloak: a token endpoint and the users resource of any realm.
type fakeKC struct {
	t          *testing.T
	mu         sync.Mutex
	tokenCalls int
	forms      []map[string]string
	tokenTTL   int
	issued     string
	reject     map[string]bool // tokens the admin API answers 401 for
	users      map[string]map[string]any
	nextID     int
	lastQuery  string
	lastBody   string
	lastMethod string
	status     int // when non-zero, admin endpoints answer this
}

func newFake(t *testing.T) (*fakeKC, *httptest.Server) {
	f := &fakeKC{t: t, tokenTTL: 300, reject: map[string]bool{}, users: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeKC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
		_ = r.ParseForm()
		form := map[string]string{"path": r.URL.Path}
		for k := range r.PostForm {
			form[k] = r.PostForm.Get(k)
		}
		f.forms = append(f.forms, form)
		f.tokenCalls++
		f.issued = fmt.Sprintf("tok-%d", f.tokenCalls)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": f.issued, "expires_in": f.tokenTTL, "token_type": "Bearer"})
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if tok != f.issued || f.reject[tok] {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.lastMethod, f.lastQuery, f.lastBody = r.Method, r.URL.RawQuery, string(body)
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"errorMessage":"boom"}`))
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/admin/realms/uba/users")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case id == "" && r.Method == http.MethodPost:
		var rep map[string]any
		_ = json.Unmarshal(body, &rep)
		for _, u := range f.users {
			if u["username"] == rep["username"] || u["email"] == rep["email"] {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		f.nextID++
		nid := fmt.Sprintf("u-%d", f.nextID)
		rep["id"] = nid
		f.users[nid] = rep
		w.Header().Set("Location", "http://"+r.Host+"/admin/realms/uba/users/"+nid)
		w.WriteHeader(http.StatusCreated)
	case f.users[id] == nil:
		w.WriteHeader(http.StatusNotFound)
	case action == "execute-actions-email" && r.Method == http.MethodPut:
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(f.users[id])
	case r.Method == http.MethodPut:
		var rep map[string]any
		_ = json.Unmarshal(body, &rep)
		f.users[id] = rep
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete:
		delete(f.users, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func passwordClient(srv *httptest.Server) *Client {
	return New(config.KeycloakConfig{AdminURL: srv.URL + "/", AdminRealm: "master", Username: "admin", Password: "pw"}, srv.Client())
}

var ctx = context.Background()

func TestPasswordGrantAndCaching(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	for range 3 {
		if _, err := c.CreateUser(ctx, "uba", User{Username: fmt.Sprint(time.Now().UnixNano()), Email: fmt.Sprint(time.Now().UnixNano())}); err != nil {
			t.Fatal(err)
		}
	}
	if f.tokenCalls != 1 {
		t.Fatalf("token fetched %d times, want 1 (cached)", f.tokenCalls)
	}
	got := f.forms[0]
	if got["path"] != "/realms/master/protocol/openid-connect/token" || got["grant_type"] != "password" ||
		got["client_id"] != "admin-cli" || got["username"] != "admin" || got["password"] != "pw" {
		t.Fatalf("token form: %v", got)
	}
}

func TestClientCredentialsGrantAndExpiry(t *testing.T) {
	f, srv := newFake(t)
	c := New(config.KeycloakConfig{AdminURL: srv.URL, AdminRealm: "ops", ClientID: "unisys-admin", ClientSecret: "s3cret", Username: "ignored"}, nil)
	now := time.Unix(1_000_000, 0)
	c.now = func() time.Time { return now }
	if err := c.DeleteUser(ctx, "uba", "nope"); err != nil {
		t.Fatal(err)
	}
	got := f.forms[0]
	if got["path"] != "/realms/ops/protocol/openid-connect/token" || got["grant_type"] != "client_credentials" ||
		got["client_id"] != "unisys-admin" || got["client_secret"] != "s3cret" || got["username"] != "" {
		t.Fatalf("token form: %v", got)
	}
	now = now.Add(260 * time.Second) // 300 s token, refreshed 30 s early
	_ = c.DeleteUser(ctx, "uba", "nope")
	if f.tokenCalls != 1 {
		t.Fatalf("token refreshed too early: %d calls", f.tokenCalls)
	}
	now = now.Add(15 * time.Second) // 275 s > 270 s
	_ = c.DeleteUser(ctx, "uba", "nope")
	if f.tokenCalls != 2 {
		t.Fatalf("token not refreshed near expiry: %d calls", f.tokenCalls)
	}
}

func TestCreateUser(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	id, err := c.CreateUser(ctx, "uba", User{Username: "jdoe", Email: "j@uba.localhost", FirstName: "Jane", LastName: "Doe", Locale: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "u-1" {
		t.Fatalf("id from Location: %q", id)
	}
	u := f.users[id]
	if u["enabled"] != true || u["emailVerified"] != false || u["firstName"] != "Jane" || u["lastName"] != "Doe" || u["email"] != "j@uba.localhost" {
		t.Fatalf("representation: %v", u)
	}
	if loc := u["attributes"].(map[string]any)["locale"].([]any); len(loc) != 1 || loc[0] != "fr" {
		t.Fatalf("locale attribute: %v", u["attributes"])
	}
	if _, err := c.CreateUser(ctx, "uba", User{Username: "other", Email: "x@y"}); err != nil {
		t.Fatal(err)
	}
	if _, has := f.users["u-2"]["attributes"]; has {
		t.Fatal("attributes sent without a locale")
	}
	if _, err := c.CreateUser(ctx, "uba", User{Username: "jdoe2", Email: "j@uba.localhost"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
}

func TestSendActionsEmail(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	id, _ := c.CreateUser(ctx, "uba", User{Username: "a", Email: "a@x"})
	if err := c.SendActionsEmail(ctx, "uba", id, []string{"UPDATE_PASSWORD", "VERIFY_EMAIL"}, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if f.lastMethod != http.MethodPut || f.lastQuery != "lifespan=604800" || f.lastBody != `["UPDATE_PASSWORD","VERIFY_EMAIL"]` {
		t.Fatalf("got %s ?%s %s", f.lastMethod, f.lastQuery, f.lastBody)
	}
	if err := c.SendActionsEmailWithRedirect(ctx, "uba", id, []string{"UPDATE_PASSWORD"}, time.Hour, "unisys-web", "http://uba.localhost:5173/"); err != nil {
		t.Fatal(err)
	}
	if f.lastQuery != "client_id=unisys-web&lifespan=3600&redirect_uri=http%3A%2F%2Fuba.localhost%3A5173%2F" {
		t.Fatalf("query: %s", f.lastQuery)
	}
	if err := c.SendActionsEmail(ctx, "uba", "missing", []string{"UPDATE_PASSWORD"}, time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestSetEnabledAndUpdate(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	id, _ := c.CreateUser(ctx, "uba", User{Username: "a", Email: "a@x", FirstName: "A", Locale: "en"})
	f.users[id]["emailVerified"] = true
	f.users[id]["attributes"].(map[string]any)["other"] = []any{"keep"}

	if err := c.SetEnabled(ctx, "uba", id, false); err != nil {
		t.Fatal(err)
	}
	if f.users[id]["enabled"] != false || f.users[id]["firstName"] != "A" {
		t.Fatalf("disable: %v", f.users[id])
	}
	if err := c.SetEnabled(ctx, "uba", id, true); err != nil || f.users[id]["enabled"] != true {
		t.Fatalf("enable: %v %v", err, f.users[id])
	}

	if err := c.UpdateUser(ctx, "uba", id, User{Email: "b@x", FirstName: "B", LastName: "Bee", Locale: "fr"}); err != nil {
		t.Fatal(err)
	}
	u := f.users[id]
	attrs := u["attributes"].(map[string]any)
	if u["username"] != "a" || u["email"] != "b@x" || u["firstName"] != "B" || u["lastName"] != "Bee" ||
		u["emailVerified"] != false || attrs["locale"].([]any)[0] != "fr" || attrs["other"] == nil {
		t.Fatalf("update: %v", u)
	}
	if err := c.UpdateUser(ctx, "uba", id, User{Email: "b@x"}); err != nil {
		t.Fatal(err)
	}
	if _, has := f.users[id]["attributes"].(map[string]any)["locale"]; has {
		t.Fatal("empty Locale should remove the attribute")
	}

	if err := c.SetEnabled(ctx, "uba", "missing", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := c.UpdateUser(ctx, "uba", "missing", User{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdateConflict(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	id, _ := c.CreateUser(ctx, "uba", User{Username: "a", Email: "a@x"})
	// The fake answers every admin call with 409 from here on, so stop before GET.
	rep, err := c.getUser(ctx, "uba", id)
	if err != nil {
		t.Fatal(err)
	}
	f.status = http.StatusConflict
	if err := c.putUser(ctx, "update user", "uba", id, rep); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
}

func TestDeleteUser(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	id, _ := c.CreateUser(ctx, "uba", User{Username: "a", Email: "a@x"})
	if err := c.DeleteUser(ctx, "uba", id); err != nil || len(f.users) != 0 {
		t.Fatalf("delete: %v %v", err, f.users)
	}
	if err := c.DeleteUser(ctx, "uba", id); err != nil {
		t.Fatalf("404 on delete should be nil, got %v", err)
	}
}

func TestRefreshOn401Once(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	id, _ := c.CreateUser(ctx, "uba", User{Username: "a", Email: "a@x"})
	f.reject["tok-1"] = true // e.g. session revoked server-side
	if err := c.SetEnabled(ctx, "uba", id, false); err != nil {
		t.Fatal(err)
	}
	if f.tokenCalls != 2 {
		t.Fatalf("token calls %d, want 2", f.tokenCalls)
	}
	f.reject["tok-2"], f.reject["tok-3"] = true, true // still 401 after refresh → give up
	err := c.DeleteUser(ctx, "uba", id)
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusUnauthorized {
		t.Fatalf("want StatusError 401, got %v", err)
	}
	if f.tokenCalls != 3 {
		t.Fatalf("token calls %d, want 3 (one refresh per call)", f.tokenCalls)
	}
}

func TestUnexpectedStatusAndSecrets(t *testing.T) {
	f, srv := newFake(t)
	c := passwordClient(srv)
	f.status = http.StatusInternalServerError
	err := c.SendActionsEmail(ctx, "uba", "x", []string{"UPDATE_PASSWORD"}, time.Hour)
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 500 || !strings.Contains(se.Body, "boom") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "tok-") || strings.Contains(err.Error(), "pw") {
		t.Fatalf("secret in error: %v", err)
	}
	if _, err := New(config.KeycloakConfig{}, nil).CreateUser(ctx, "uba", User{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}
