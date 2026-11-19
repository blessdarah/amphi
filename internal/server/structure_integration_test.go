//go:build integration

package server

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// owner runs fn on a throwaway school's rows, as the database owner (RLS set to the school).
func owner(t *testing.T, a *App, slug string, fn func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error) {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var tid uuid.UUID
	if err := pool.QueryRow(ctx, `select id from tenants where slug = $1`, slug).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			return err
		}
		return fn(ctx, tx, tid)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// addPeople gives a throwaway school more people with accounts; role "" means none.
func addPeople(t *testing.T, a *App, slug string, people map[string]string) {
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for login, role := range people {
			pid, uid := seedID(slug, "person:"+login), seedID(slug, "user:"+login)
			if _, err := tx.Exec(ctx, `insert into persons (id, tenant_id, family_name, given_names, date_of_birth)
				values ($1, $2, 'Test', $3, '1980-01-01')`, pid, tid, login); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into users (id, tenant_id, person_id, oidc_subject) values ($1, $2, $3, $4)`,
				uid, tid, pid, uid.String()); err != nil {
				return err
			}
			if role == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by)
				values ($1, $2, $3, $4, 'institution', '2026-01-01', $3)`, uuid.New(), tid, uid, role); err != nil {
				return err
			}
		}
		return nil
	})
}

// A-03 prerequisites (Paper P0-03): unit details, the system administrator doing the set-up,
// moving a department while onboarding, the structure tree, and head appointments once live.
func TestStructureWhileOnboarding(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	sa, bursar := as(t, a, slug, "sysadmin"), as(t, a, slug, "bursar")

	// The system administrator loads the structure before go-live, with a founding date and colour.
	st, sci := sa.do("POST", "/v1/faculties", map[string]any{"code": "SC", "nameEn": "Faculty of Science", "nameFr": "Faculté des Sciences",
		"established": "1993-10-01", "colour": "blue"})
	if st != 201 || sci["status"] != "active" || sci["established"] != "1993-10-01" || sci["colour"] != "blue" {
		t.Fatalf("faculty: %d %v", st, sci)
	}
	if st, b := sa.do("POST", "/v1/faculties", map[string]any{"code": "FUT", "nameEn": "Future", "nameFr": "Futur",
		"established": time.Now().AddDate(0, 0, 3).Format(time.DateOnly)}); st != 422 || b["code"] != "request.invalid" {
		t.Fatalf("founded in the future: %d %v", st, b)
	}
	_, arts := sa.do("POST", "/v1/faculties", map[string]any{"code": "AR", "nameEn": "Faculty of Arts", "nameFr": "Faculté des Arts"})
	st, csc := sa.do("POST", "/v1/departments", map[string]any{"facultyId": arts["id"], "code": "CSC", "nameEn": "Computer Science", "nameFr": "Informatique"})
	if st != 201 {
		t.Fatalf("department: %d %v", st, csc)
	}
	if st, b := bursar.do("POST", "/v1/departments", map[string]any{"facultyId": arts["id"], "code": "MAT", "nameEn": "Maths", "nameFr": "Maths"}); st != 403 {
		t.Fatalf("bursar: %d %v", st, b)
	}

	// Edit: the colour and date change, an empty colour clears it.
	st, edited := sa.do("PATCH", "/v1/faculties/"+arts["id"].(string), map[string]any{"version": 1, "colour": "rose", "established": "1993-10-01"})
	if st != 200 || edited["colour"] != "rose" || edited["version"] != float64(2) {
		t.Fatalf("edit: %d %v", st, edited)
	}
	if st, b := sa.do("PATCH", "/v1/faculties/"+arts["id"].(string), map[string]any{"version": 2, "colour": ""}); st != 200 || b["colour"] != nil {
		t.Fatalf("clear colour: %d %v", st, b)
	}

	// Computer Science was put in Arts by mistake: while onboarding it moves, and the Dean of
	// Science's scope follows it at once (the closure is rewritten).
	if st, b := sa.do("POST", "/v1/departments/"+csc["id"].(string)+"/move", map[string]any{"version": 1, "facultyId": arts["id"]}); st != 422 || b["code"] != "orgunit.same_faculty" {
		t.Fatalf("same faculty: %d %v", st, b)
	}
	st, moved := sa.do("POST", "/v1/departments/"+csc["id"].(string)+"/move", map[string]any{"version": 1, "facultyId": sci["id"]})
	if st != 200 || moved["facultyId"] != sci["id"] {
		t.Fatalf("move: %d %v", st, moved)
	}
	var depth int
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select coalesce(max(depth), -1) from org_closure where ancestor_id = $1 and descendant_id = $2`,
			uuid.MustParse(sci["id"].(string)), uuid.MustParse(csc["id"].(string))).Scan(&depth)
	})
	var stale int
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select count(*) from org_closure where ancestor_id = $1 and descendant_id = $2`,
			uuid.MustParse(arts["id"].(string)), uuid.MustParse(csc["id"].(string))).Scan(&stale)
	})
	if depth != 1 || stale != 0 {
		t.Fatalf("closure after the move: depth %d under Science, %d rows under Arts", depth, stale)
	}

	// The tree: Science with its department, nobody heads anything yet.
	st, tree := sa.do("GET", "/v1/structure", nil)
	if st != 200 || tree["vacant"] != float64(3) {
		t.Fatalf("structure: %d %v", st, tree)
	}
	fs := tree["faculties"].([]any)
	if len(fs) != 2 || fs[1].(map[string]any)["code"] != "SC" || len(fs[1].(map[string]any)["departments"].([]any)) != 1 {
		t.Fatalf("faculties: %v", fs)
	}

	// The system administrator appoints directly while onboarding; the tree shows the head.
	addPeople(t, a, slug, map[string]string{"atanga": ""})
	if st, b := sa.do("POST", "/v1/role-assignments", map[string]any{"userId": seedID(slug, "user:atanga").String(), "role": "hod",
		"scopeId": csc["id"], "reason": "set-up"}); st != 201 {
		t.Fatalf("assign: %d %v", st, b)
	}
	_, tree = bursar.do("GET", "/v1/structure", nil) // anyone signed in browses it
	scDept := tree["faculties"].([]any)[1].(map[string]any)["departments"].([]any)[0].(map[string]any)
	if head, _ := scDept["head"].(map[string]any); head == nil || head["name"] != "atanga Test" || tree["vacant"] != float64(2) {
		t.Fatalf("head in the tree: %v", scDept)
	}

	// Archiving a faculty with an active department is refused.
	if st, b := sa.do("POST", "/v1/faculties/"+sci["id"].(string)+"/archive", map[string]any{"version": 1}); st != 409 || b["code"] != "orgunit.in_use" {
		t.Fatalf("archive in use: %d %v", st, b)
	}
}

func TestHeadAppointmentsOnceLive(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor", "tanyi": "", "asong": "", "ndi": ""})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error { // live before the first request (tenant cache)
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc, sa := as(t, a, slug, "registrar"), as(t, a, slug, "vc"), as(t, a, slug, "sysadmin")
	user := func(login string) string { return seedID(slug, "user:"+login).String() }

	// Live: a new faculty is a proposal for the VC; the system administrator no longer edits the structure.
	_, sci := registrar.do("POST", "/v1/faculties", map[string]any{"code": "SC", "nameEn": "Faculty of Science", "nameFr": "Faculté des Sciences"})
	if st, b := sa.do("POST", "/v1/faculties", map[string]any{"code": "AR", "nameEn": "Arts", "nameFr": "Arts"}); st != 403 {
		t.Fatalf("sysadmin once live: %d %v", st, b)
	}
	if st, b := vc.do("POST", "/v1/faculties/"+sci["id"].(string)+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve: %d %v", st, b)
	}
	_, phy := registrar.do("POST", "/v1/departments", map[string]any{"facultyId": sci["id"], "code": "PHY", "nameEn": "Physics", "nameFr": "Physique"})
	if st, b := registrar.do("POST", "/v1/departments/"+phy["id"].(string)+"/move", map[string]any{"version": 1, "facultyId": sci["id"]}); st != 409 || b["code"] != "orgunit.move_live" {
		t.Fatalf("move once live: %d %v", st, b)
	}

	// The registrar proposes a Dean; the VC confirms. Nobody confirms their own proposal.
	st, dean := registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": sci["id"], "role": "dean", "userId": user("tanyi"), "reason": "Senate 2026/41"})
	if st != 201 || dean["status"] != "pending" {
		t.Fatalf("propose dean: %d %v", st, dean)
	}
	if st, b := registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": sci["id"], "role": "dean", "userId": user("ndi")}); st != 409 || b["code"] != "role.appointment_waiting" {
		t.Fatalf("second proposal: %d %v", st, b)
	}
	if st, b := registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": phy["id"], "role": "dean", "userId": user("ndi")}); st != 422 || b["code"] != "role.wrong_scope" {
		t.Fatalf("dean over a department: %d %v", st, b)
	}
	if st, b := registrar.do("POST", "/v1/head-appointments/"+dean["id"].(string)+"/confirm", map[string]any{"version": 1}); st != 403 {
		t.Fatalf("registrar confirms: %d %v", st, b)
	}
	_, tree := registrar.do("GET", "/v1/structure", nil)
	if p, _ := tree["faculties"].([]any)[0].(map[string]any)["pending"].(map[string]any); p == nil || p["name"] != "tanyi Test" {
		t.Fatalf("pending in the tree: %v", tree)
	}
	st, dean = vc.do("POST", "/v1/head-appointments/"+dean["id"].(string)+"/confirm", map[string]any{"version": 1})
	if st != 200 || dean["status"] != "confirmed" || dean["assignmentId"] == nil {
		t.Fatalf("confirm dean: %d %v", st, dean)
	}

	// Now the Dean confirms a head of department for Physics (the HOD is in their faculty).
	tanyi := as(t, a, slug, "tanyi")
	_, hod := registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": phy["id"], "role": "hod", "userId": user("asong")})
	st, mine := tanyi.do("GET", "/v1/head-appointments?toDecide=true", nil)
	if st != 200 || len(mine["items"].([]any)) != 1 {
		t.Fatalf("dean's inbox: %d %v", st, mine)
	}
	if st, b := tanyi.do("POST", "/v1/head-appointments/"+hod["id"].(string)+"/decline", map[string]any{"version": 1}); st != 422 {
		t.Fatalf("decline without a reason: %d %v", st, b)
	}
	if st, b := tanyi.do("POST", "/v1/head-appointments/"+hod["id"].(string)+"/decline", map[string]any{"version": 1, "reason": "on leave"}); st != 200 || b["status"] != "declined" {
		t.Fatalf("decline: %d %v", st, b)
	}
	_, hod = registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": phy["id"], "role": "hod", "userId": user("ndi")})
	if st, b := tanyi.do("POST", "/v1/head-appointments/"+hod["id"].(string)+"/confirm", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("dean confirms hod: %d %v", st, b)
	}
	if st, b := registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": phy["id"], "role": "hod", "userId": user("asong")}); st != 409 || b["code"] != "role.post_taken" {
		t.Fatalf("post taken: %d %v", st, b)
	}
	_, tree = registrar.do("GET", "/v1/structure", nil)
	if tree["vacant"] != float64(0) {
		t.Fatalf("every post filled: %v", tree)
	}

	// Withdrawing: only before a decision.
	_, other := registrar.do("POST", "/v1/faculties", map[string]any{"code": "LW", "nameEn": "Law", "nameFr": "Droit"})
	vc.do("POST", "/v1/faculties/"+other["id"].(string)+"/approve", map[string]any{"version": 1})
	_, w := registrar.do("POST", "/v1/head-appointments", map[string]any{"unitId": other["id"], "role": "dean", "userId": user("asong")})
	if st, b := registrar.do("POST", "/v1/head-appointments/"+w["id"].(string)+"/withdraw", map[string]any{"version": 1}); st != 200 || b["status"] != "withdrawn" {
		t.Fatalf("withdraw: %d %v", st, b)
	}
	if st, b := vc.do("POST", "/v1/head-appointments/"+w["id"].(string)+"/confirm", map[string]any{"version": 2}); st != 409 || b["code"] != "role.appointment_decided" {
		t.Fatalf("confirm withdrawn: %d %v", st, b)
	}
}
