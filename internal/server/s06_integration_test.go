//go:build integration

package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/identity"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/config"
	"unisys/internal/tenancy"
)

// S-06 against the seeded database (make migrate-up seed), through the real router and
// middleware chain. Only token verification is faked: the subject in the "token" is used as-is.

type subjectVerifier struct{}

func (subjectVerifier) Verify(_ context.Context, t tenancy.Tenant, raw string) (identity.Claims, error) {
	return identity.Claims{Subject: raw}, nil
}

func integrationApp(t *testing.T) *App {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL not set")
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	a, err := Build(context.Background(), cfg, "api-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if err := a.StartupChecks(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.inf.auth = subjectVerifier{}
	a.handler = newRouter(cfg, a.inf, a)
	return a
}

func tenantBySlug(t *testing.T, a *App, slug string) tenancy.Tenant {
	t.Helper()
	tn, err := a.inf.tenants.ByHost(context.Background(), slug+".localhost")
	if err != nil {
		t.Fatal(err)
	}
	return tn
}

// subject looks up the seeded user of the student with this matricule.
func subject(t *testing.T, a *App, slug, matricule string) (sub string, studentID uuid.UUID) {
	t.Helper()
	ctx := tenancy.With(context.Background(), tenantBySlug(t, a, slug))
	err := a.db.ReadTx(ctx, func(ctx context.Context) error {
		return connQueryRow(ctx, `select u.oidc_subject, s.id from users u join students s on s.person_id = u.person_id
			where s.matricule = $1`, matricule).Scan(&sub, &studentID)
	})
	if err != nil {
		t.Fatalf("subject for %s/%s: %v", slug, matricule, err)
	}
	return sub, studentID
}

func getFees(t *testing.T, a *App, host, token string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", "/v1/me/fees", nil)
	req.Host = host
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestS06MyFees(t *testing.T) {
	a := integrationApp(t)
	sub40, _ := subject(t, a, "uba", "24SC0040")
	sub01, _ := subject(t, a, "uba", "24SC0001")

	code, body := getFees(t, a, "uba.localhost", sub40)
	if code != 200 {
		t.Fatalf("student40: %d %v", code, body)
	}
	sum := body["summary"].(map[string]any)
	if sum["total"].(float64) != 350000 || sum["paid"].(float64) != 50000 || sum["balance"].(float64) != 300000 {
		t.Errorf("summary %v", sum)
	}
	holds := body["holds"].([]any)
	if len(holds) != 1 {
		t.Fatalf("holds %v", holds)
	}
	clear := holds[0].(map[string]any)["gate"].(map[string]any)["clear"].(map[string]any)
	if clear["type"] != "pay_instalment" || clear["params"].(map[string]any)["amount"].(float64) != 100000 {
		t.Errorf("clear action %v", clear)
	}

	if code, body := getFees(t, a, "uba.localhost", sub01); code != 200 || len(body["holds"].([]any)) != 0 {
		t.Errorf("student01: %d %v", code, body)
	}
	// A uba subject has no account at inst: RLS hides the users row.
	if code, body := getFees(t, a, "inst.localhost", sub40); code != 403 || body["code"] != "identity.no_account" {
		t.Errorf("cross-tenant subject: %d %v", code, body["code"])
	}
	if code, _ := getFees(t, a, "uba.localhost", ""); code != 401 {
		t.Errorf("no token: %d", code)
	}
}

func TestS06Gates(t *testing.T) {
	a := integrationApp(t)
	ctx := tenancy.With(context.Background(), tenantBySlug(t, a, "uba"))
	ctx = actor.With(ctx, actor.System(actor.KindSystem))

	cases := map[string][]string{
		"24SC0001": nil,                                                             // enrolled, paid
		"24SC0040": {string(gate.HoldRegistration)},                                 // part-paid → hold
		"24SC0049": {string(gate.StatusNotEnrolled), string(gate.HoldRegistration)}, // not enrolled this year + unpaid
	}
	for matricule, want := range cases {
		_, sid := subject(t, a, "uba", matricule)
		var res gate.Result
		err := a.db.ReadTx(ctx, func(ctx context.Context) error {
			var err error
			res, err = a.gates.Check(ctx, sid, gate.RegistrationSubmit)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, g := range res.Blocked {
			got = append(got, g.Code)
		}
		if len(got) != len(want) {
			t.Errorf("%s: blocked %v want %v", matricule, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: blocked %v want %v", matricule, got, want)
			}
		}
	}
}
