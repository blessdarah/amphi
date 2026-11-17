//go:build integration

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/tenancy"
)

// M03 course bank CRUD against the seeded database, through the real router and
// middleware chain. Subjects are the seeded users' ids (cmd/devtool/seed.go).

var seedNS = uuid.MustParse("6f1c3c56-2f7e-4a43-9d5b-1d1a3b0f7a10")

func seedID(tenant, name string) uuid.UUID { return uuid.NewSHA1(seedNS, []byte(tenant+":"+name)) }

type caller struct {
	t      *testing.T
	a      *App
	host   string
	token  string
	locale string // Accept-Language when set
}

func (c caller) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = c.host
	req.Header.Set("Authorization", "Bearer "+c.token)
	if c.locale != "" {
		req.Header.Set("Accept-Language", c.locale)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	c.a.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func as(t *testing.T, a *App, tenant, user string) caller {
	return caller{t: t, a: a, host: tenant + ".localhost", token: seedID(tenant, "user:"+user).String()}
}

func TestCourseCRUD(t *testing.T) {
	a := integrationApp(t)
	hod, otherHOD, registrar, student := as(t, a, "uba", "hod_csc"), as(t, a, "uba", "hod_mat"), as(t, a, "uba", "registrar"), as(t, a, "uba", "student01")
	csc := seedID("uba", "dept:CSC").String()
	// A fresh code per run, because deleted codes stay reserved: "T" + 3 letters + 3 digits.
	code := fmt.Sprintf("T%c%c%c%03d", 'A'+rand.IntN(26), 'A'+rand.IntN(26), 'A'+rand.IntN(26), rand.IntN(1000))
	newCourse := map[string]any{
		"departmentId": csc, "code": code, "titleEn": "Compilers", "titleFr": "Compilation", "credits": 6,
		"hours": map[string]int{"lecture": 30, "tutorial": 15, "practical": 15}, "weighting": map[string]int{"ca": 30, "exam": 70},
	}

	// create: permissions and validation
	if st, b := student.do("POST", "/v1/courses", newCourse); st != 403 || b["code"] != "access.denied" {
		t.Fatalf("student create: %d %v", st, b)
	}
	if st, b := otherHOD.do("POST", "/v1/courses", newCourse); st != 403 {
		t.Fatalf("HOD of another department: %d %v", st, b)
	}
	bad := clone(newCourse)
	bad["weighting"] = map[string]int{"ca": 50, "exam": 70}
	if st, b := hod.do("POST", "/v1/courses", bad); st != 422 || b["params"].(map[string]any)["field"] != "weighting" {
		t.Fatalf("bad weighting: %d %v", st, b)
	}
	bad = clone(newCourse)
	bad["credits"] = 40
	if st, b := hod.do("POST", "/v1/courses", bad); st != 422 || b["errors"].([]any)[0].(map[string]any)["location"] != "body.credits" {
		t.Fatalf("credits out of range: %d %v", st, b)
	}
	st, created := hod.do("POST", "/v1/courses", newCourse)
	if st != 201 || created["code"] != code || created["status"] != "active" || created["version"].(float64) != 1 || created["language"] != "en" {
		t.Fatalf("create: %d %v", st, created)
	}
	id := created["id"].(string)
	if st, b := registrar.do("POST", "/v1/courses", newCourse); st != 409 || b["code"] != "course.code_taken" {
		t.Fatalf("duplicate code: %d %v", st, b)
	}

	// read: anyone signed in at the school, never another school
	if st, b := student.do("GET", "/v1/courses/"+id, nil); st != 200 || b["title"] != "Compilers" {
		t.Fatalf("student get: %d %v", st, b)
	}
	if st, b := as(t, a, "inst", "student01").do("GET", "/v1/courses/"+id, nil); st != 404 {
		t.Fatalf("other school: %d %v", st, b)
	}
	st, page := student.do("GET", "/v1/courses?departmentId="+csc+"&status=active&limit=2", nil)
	if st != 200 || len(page["items"].([]any)) != 2 || page["nextAfter"] == nil {
		t.Fatalf("list page 1: %d %v", st, page)
	}
	st, page2 := student.do("GET", "/v1/courses?departmentId="+csc+"&status=active&limit=2&after="+page["nextAfter"].(string), nil)
	if st != 200 || page2["items"].([]any)[0].(map[string]any)["code"].(string) <= page["nextAfter"].(string) {
		t.Fatalf("list page 2: %d %v", st, page2)
	}
	if st, b := student.do("GET", "/v1/courses?q=structures", nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("search by French title: %d %v", st, b)
	}

	// update: optimistic concurrency
	if st, b := hod.do("PATCH", "/v1/courses/"+id, map[string]any{"version": 1, "titleEn": "Compiler Construction", "credits": 5}); st != 200 ||
		b["titleEn"] != "Compiler Construction" || b["titleFr"] != "Compilation" || b["credits"].(float64) != 5 || b["version"].(float64) != 2 {
		t.Fatalf("update: %d %v", st, b)
	}
	if st, b := registrar.do("PATCH", "/v1/courses/"+id, map[string]any{"version": 1, "titleEn": "Late edit"}); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale version: %d %v", st, b)
	}
	if st, b := otherHOD.do("PATCH", "/v1/courses/"+id, map[string]any{"version": 2, "titleEn": "Not mine"}); st != 403 {
		t.Fatalf("other HOD update: %d %v", st, b)
	}

	// retire, then nothing else is allowed
	if st, b := hod.do("POST", "/v1/courses/"+id+"/retire", map[string]any{"version": 2, "reason": "Merged into CSC301"}); st != 200 ||
		b["status"] != "retired" || b["retiredAt"] == nil || b["version"].(float64) != 3 {
		t.Fatalf("retire: %d %v", st, b)
	}
	if st, b := hod.do("PATCH", "/v1/courses/"+id, map[string]any{"version": 3, "titleEn": "x"}); st != 409 || b["code"] != "course.not_active" {
		t.Fatalf("edit retired: %d %v", st, b)
	}

	// delete: a second, unused course; its code stays reserved
	other := clone(newCourse)
	other["code"] = code + "A"
	st, b := registrar.do("POST", "/v1/courses", other)
	if st != 201 {
		t.Fatalf("create second: %d %v", st, b)
	}
	id2 := b["id"].(string)
	if st, b := registrar.do("DELETE", "/v1/courses/"+id2+"?version=1", nil); st != 204 {
		t.Fatalf("delete: %d %v", st, b)
	}
	if st, _ := student.do("GET", "/v1/courses/"+id2, nil); st != 404 {
		t.Fatalf("get deleted: %d", st)
	}
	if st, b := registrar.do("POST", "/v1/courses", other); st != 409 || b["code"] != "course.code_taken" {
		t.Fatalf("reuse deleted code: %d %v", st, b)
	}

	// every change wrote one audit row and one outbox event, in the same transaction
	var audits, events int
	ctx := asTenant(t, a, "uba")
	err := a.db.ReadTx(ctx, func(ctx2 context.Context) error {
		if err := connQueryRow(ctx2, `select count(*) from audit_log where entity_id = any($1)`, []uuid.UUID{uuid.MustParse(id), uuid.MustParse(id2)}).Scan(&audits); err != nil {
			return err
		}
		return connQueryRow(ctx2, `select count(*) from outbox_events where aggregate_id = any($1)`, []uuid.UUID{uuid.MustParse(id), uuid.MustParse(id2)}).Scan(&events)
	})
	if err != nil || audits != 5 || events != 5 { // create, update, retire + create, delete
		t.Fatalf("audit %d, outbox %d, err %v", audits, events, err)
	}
}

func asTenant(t *testing.T, a *App, slug string) context.Context {
	return tenancy.With(context.Background(), tenantBySlug(t, a, slug))
}

func clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
