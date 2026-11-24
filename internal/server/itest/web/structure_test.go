//go:build integration

package web

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/orgunit"
)

// A-03 in the web app (Paper P0-03), while the school is onboarding: the empty state, a new
// faculty with its Dean, a department, moving it, the org chart, archiving, and the import.
func TestWebStructureWhileOnboarding(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"tanyi": "", "asong": ""})
	sa, bursar := webSession(t, a, slug, "sysadmin"), webSession(t, a, slug, "bursar")
	user := func(login string) string { return seedID(slug, "user:"+login).String() }

	// Nothing yet: the empty state; the bursar browses but can't add.
	if st, body, _ := sa.get("/admin/structure"); st != 200 || !strings.Contains(body, "Import from spreadsheet") || !strings.Contains(body, "Add first faculty") {
		t.Fatalf("empty: %d", st)
	}
	if st, body, _ := bursar.get("/admin/structure"); st != 200 || strings.Contains(body, "Add first faculty") {
		t.Fatalf("bursar empty: %d", st)
	}

	// The New faculty drawer: a person search keeps what was typed; a bad code stays in the drawer.
	form := url.Values{"nameEn": {"Faculty of Science"}, "nameFr": {"Faculté des Sciences"}, "code": {"sc"}, "type": {"faculty"},
		"established": {"1993-10-01"}, "colour": {"blue"}, "who": {"tanyi"}, "years": {"3"}}
	search := cloneValues(form)
	search.Set("do", "search")
	if st, body, _ := sa.post("/admin/structure/faculties", search); st != 200 || !strings.Contains(body, `value="Faculty of Science"`) ||
		!strings.Contains(body, "tanyi Test") {
		t.Fatalf("search: %d", st)
	}
	bad := cloneValues(form)
	bad.Set("code", "1X")
	bad.Del("who") // a name typed with nobody picked is a person search, not a save
	if st, body, _ := sa.post("/admin/structure/faculties", bad); st != 422 || !strings.Contains(body, "Use 2 to 8 letters") {
		t.Fatalf("bad code: %d", st)
	}
	form.Set("head", user("tanyi"))
	st, _, to := sa.post("/admin/structure/faculties", form)
	if st != 303 || !strings.HasPrefix(to, "/admin/structure/") || strings.Contains(to, "note=") {
		t.Fatalf("create: %d %s", st, to)
	}
	sci := strings.TrimPrefix(to, "/admin/structure/")

	// The faculty's page: its Dean, appointed straight away while onboarding.
	if st, body, _ := sa.get(to); st != 200 || !strings.Contains(body, "tanyi Test") || !strings.Contains(body, "Add department") {
		t.Fatalf("faculty page: %d", st)
	}
	if st, body, _ := sa.get(to + "?glance=1"); st != 200 || !strings.Contains(body, "Faculty at a glance") {
		t.Fatalf("glance: %d", st)
	}

	// A department, then a second faculty to move it to.
	if st, _, back := sa.post(to+"/departments", url.Values{"nameEn": {"Computer Science"}, "nameFr": {"Informatique"}, "code": {"CSC"}}); st != 303 || back != to {
		t.Fatalf("department: %d %s", st, back)
	}
	_, _, art := sa.post("/admin/structure/faculties", url.Values{"nameEn": {"Faculty of Arts"}, "nameFr": {"Faculté des Arts"}, "code": {"AR"}, "type": {"faculty"}})
	f, _ := mustStructure(t, a, slug).Find(uuid.MustParse(sci))
	csc := f.Departments[0]
	if st, body, _ := sa.get(to + "?move=" + csc.ID.String()); st != 200 || !strings.Contains(body, "Move Computer Science") {
		t.Fatalf("move dialog: %d", st)
	}
	st, _, moved := sa.post("/admin/structure/departments/"+csc.ID.String()+"/move", url.Values{"version": {strconv.Itoa(csc.Version)},
		"faculty": {strings.TrimPrefix(art, "/admin/structure/")}})
	if st != 303 || moved != art {
		t.Fatalf("move: %d %s", st, moved)
	}

	// Appoint its head from the Arts page; the lists and the chart show it.
	if st, _, _ := sa.post("/admin/structure/heads", url.Values{"unit": {csc.ID.String()}, "head": {user("asong")}, "years": {"3"}}); st != 303 {
		t.Fatalf("appoint: %d", st)
	}
	if st, body, _ := sa.get("/admin/structure?tab=departments"); st != 200 || !strings.Contains(body, "asong Test") || !strings.Contains(body, "AR") {
		t.Fatalf("departments: %d", st)
	}
	if st, body, _ := sa.get("/admin/structure?tab=chart"); st != 200 || !strings.Contains(body, "Computer Science") || !strings.Contains(body, "Faculty of Science") {
		t.Fatalf("chart: %d", st)
	}
	if st, body, _ := sa.get("/admin/structure"); st != 200 || !strings.Contains(body, "Ready") || !strings.Contains(body, "1 faculty isn&#39;t ready.") {
		t.Fatalf("faculties list: %d", st)
	}
	// The records tables: filters as chips (the old ?show=notready too), tabs and search keep them.
	if st, body, _ := sa.get("/admin/structure?show=notready"); st != 200 || !strings.Contains(body, "Setup is") || !strings.Contains(body, `href="`+art+`"`) ||
		strings.Contains(body, `href="`+to+`"`) || !strings.Contains(body, "1 faculty matches") || !strings.Contains(body, `href="/admin/structure?setup=notready&amp;show=archived"`) ||
		!strings.Contains(body, `class="c-pager"`) {
		t.Fatalf("not ready: %d", st)
	}
	if st, body, _ := sa.get("/admin/structure?tab=departments&head=filled&new=1"); st != 200 || !strings.Contains(body, "Head of department is") ||
		!strings.Contains(body, "asong Test") || !strings.Contains(body, `<input type="hidden" name="head" value="filled">`) ||
		!strings.Contains(body, `href="/admin/structure?tab=departments"`) || !strings.Contains(body, "1 department matches") {
		t.Fatalf("departments filter: %d", st)
	}
	if st, body, _ := sa.get(art + "?head=vacant&edit=1"); st != 200 || !strings.Contains(body, "0 departments match") ||
		!strings.Contains(body, `href="`+art+`?head=vacant&amp;show=archived"`) || !strings.Contains(body, `href="`+art+`"`) {
		t.Fatalf("faculty's departments filter: %d", st)
	}

	// Archiving Arts is blocked by its department; Science (now empty) needs its code typed.
	if st, body, _ := sa.get(art + "?archive=1"); st != 200 || !strings.Contains(body, "Active departments") {
		t.Fatalf("archive blocked: %d", st)
	}
	f, _ = mustStructure(t, a, slug).Find(uuid.MustParse(sci))
	if st, body, _ := sa.post(to+"/archive", url.Values{"version": {strconv.Itoa(f.Version)}, "confirm": {"XX"}}); st != 422 || !strings.Contains(body, "Type SC exactly") {
		t.Fatalf("archive wrong code: %d", st)
	}
	if st, _, back := sa.post(to+"/archive", url.Values{"version": {strconv.Itoa(f.Version)}, "confirm": {"sc"}}); st != 303 || back != "/admin/structure?show=archived" {
		t.Fatalf("archive: %d %s", st, back)
	}

	// Import: a dry run lists row errors with their cells; a clean file imports.
	csv := "code,name_en,name_fr\nLW,Faculty of Law,Faculté de Droit\nLW,Again,Encore\n"
	if st, body, _ := upload(t, sa, "faculties", "f.csv", csv, "check"); st != 422 || !strings.Contains(body, "This code appears earlier") || !strings.Contains(body, "Again") {
		t.Fatalf("import errors: %d", st)
	}
	if st, body, _ := upload(t, sa, "faculties", "f.csv", "code,name_en,name_fr\nLW,Faculty of Law,Faculté de Droit\n", "check"); st != 200 || !strings.Contains(body, "Import 1 rows") {
		t.Fatalf("import check: %d", st)
	}
	if st, _, back := upload(t, sa, "faculties", "f.csv", "code,name_en,name_fr\nLW,Faculty of Law,Faculté de Droit\n", "import"); st != 303 || back != "/admin/structure?imported=1" {
		t.Fatalf("import: %d %s", st, back)
	}
	if st, body, _ := sa.get("/admin/structure/import/template?kind=departments"); st != 200 || !strings.HasPrefix(body, "faculty_code,code,name_en,name_fr") {
		t.Fatalf("template: %d %q", st, body)
	}
	if st, _, _ := bursar.get("/admin/structure/import"); st != 403 {
		t.Fatalf("bursar import: %d", st)
	}
}

// Once live: the registrar proposes a faculty and a head; the VC approves and confirms.
func TestWebStructureOnceLive(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor", "tanyi": ""})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "vc")

	_, _, to := registrar.post("/admin/structure/faculties", url.Values{"nameEn": {"Faculty of Law"}, "nameFr": {"Faculté de Droit"}, "code": {"LW"}, "type": {"faculty"}})
	if st, body, _ := registrar.get(to); st != 200 || !strings.Contains(body, "Waiting for the Vice-Chancellor") || strings.Contains(body, ">Approve<") {
		t.Fatalf("proposed, as the registrar: %d", st)
	}
	if st, body, _ := vc.get(to); st != 200 || !strings.Contains(body, ">Approve<") {
		t.Fatalf("proposed, as the VC: %d", st)
	}
	f, _ := mustStructure(t, a, slug).Find(uuid.MustParse(strings.TrimPrefix(to, "/admin/structure/")))
	if st, _, _ := vc.post(to+"/approve", url.Values{"version": {strconv.Itoa(f.Version)}}); st != 303 {
		t.Fatalf("approve: %d", st)
	}

	// The registrar proposes the Dean: the drawer says the VC confirms; the page shows Awaiting VC.
	if st, body, _ := registrar.get(to + "?appoint=" + f.ID.String() + "&head=" + seedID(slug, "user:tanyi").String()); st != 200 ||
		!strings.Contains(body, "Needs Vice-Chancellor confirmation") {
		t.Fatalf("appoint drawer: %d", st)
	}
	if st, _, _ := registrar.post("/admin/structure/heads", url.Values{"unit": {f.ID.String()}, "head": {seedID(slug, "user:tanyi").String()}}); st != 303 {
		t.Fatalf("propose: %d", st)
	}
	f, _ = mustStructure(t, a, slug).Find(f.ID)
	if f.Pending == nil {
		t.Fatal("no pending appointment")
	}
	ap := f.Pending.AppointmentID.String()
	if st, body, _ := vc.get(to + "?appointment=" + ap); st != 200 || !strings.Contains(body, ">Confirm<") {
		t.Fatalf("vc dialog: %d", st)
	}
	if st, body, _ := registrar.get(to + "?appointment=" + ap); st != 200 || strings.Contains(body, ">Confirm<") || !strings.Contains(body, ">Withdraw<") {
		t.Fatalf("registrar dialog: %d", st)
	}
	if st, _, _ := vc.post("/admin/structure/appointments/"+ap+"/confirm", url.Values{"version": {"1"}, "faculty": {f.ID.String()}}); st != 303 {
		t.Fatalf("confirm: %d", st)
	}
	if f, _ = mustStructure(t, a, slug).Find(f.ID); f.Head == nil || f.Head.Name != "tanyi Test" {
		t.Fatalf("dean: %+v", f.Head)
	}
}

// Bulk decisions: the registrar proposes three faculties; on the Proposed tab the VC ticks them
// and approves or refuses many at once. A row that changed since the page was loaded is named
// in the report, not overwritten; a refusal needs a reason.
func TestWebStructureBulkDecisions(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor"})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "vc")
	ids := map[string]uuid.UUID{}
	for _, code := range []string{"LW", "MD", "AG"} {
		_, _, to := registrar.post("/admin/structure/faculties", url.Values{"nameEn": {"Faculty " + code}, "nameFr": {"Faculté " + code}, "code": {code}, "type": {"faculty"}})
		ids[code] = uuid.MustParse(strings.TrimPrefix(to, "/admin/structure/"))
	}
	box := func(code string, version int) string { return ids[code].String() + ":" + strconv.Itoa(version) }

	// only who may approve gets the tick boxes and the bar
	if st, body, _ := registrar.get("/admin/structure?show=proposed"); st != 200 || strings.Contains(body, `id="faculties-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatalf("registrar sees the bulk bar: %d", st)
	}
	st, body, _ := vc.get("/admin/structure?show=proposed")
	if st != 200 || !strings.Contains(body, `<form class="c-bulk" id="faculties-bulk" method="post" action="/admin/structure/bulk"`) ||
		!strings.Contains(body, `value="`+box("LW", 1)+`" form="faculties-bulk"`) || !strings.Contains(body, `class="c-bulk__box c-bulk__all" type="checkbox" form="faculties-bulk"`) ||
		!strings.Contains(body, `name="back" value="/admin/structure?show=proposed"`) || !strings.Contains(body, "Refuse selected") {
		t.Fatalf("vc proposed tab: %d", st)
	}
	// the Active tab has no bulk actions
	if _, body, _ := vc.get("/admin/structure"); strings.Contains(body, `id="faculties-bulk"`) {
		t.Fatal("bulk bar on the Active tab")
	}

	// approve LW and MD; MD's version is stale
	st, body, _ = vc.post("/admin/structure/bulk", url.Values{"do": {"approve"}, "back": {"/admin/structure?show=proposed"},
		"id": {box("LW", 1), box("MD", 7), "nonsense"}})
	if st != 200 || !strings.Contains(body, "1 approved") || !strings.Contains(body, "1 couldn&#39;t be done") ||
		!strings.Contains(body, "MD · Faculty MD") || !strings.Contains(body, "It changed since you loaded the page") {
		t.Fatalf("bulk approve: %d\n%s", st, body)
	}
	s := mustStructure(t, a, slug)
	if f, _ := s.Find(ids["LW"]); f.Status != orgunit.StatusActive {
		t.Fatalf("LW: %s", f.Status)
	}
	if f, _ := s.Find(ids["MD"]); f.Status != orgunit.StatusProposed {
		t.Fatalf("MD: %s", f.Status)
	}

	// refuse without a reason: nothing refused; with one: both
	if _, body, _ := vc.post("/admin/structure/bulk", url.Values{"do": {"refuse"}, "back": {"/admin/structure?show=proposed"}, "id": {box("MD", 1)}}); !strings.Contains(body, "Give a reason.") {
		t.Fatal("refused without a reason")
	}
	st, body, _ = vc.post("/admin/structure/bulk", url.Values{"do": {"refuse"}, "reason": {"", "Not in the strategic plan"},
		"back": {"https://evil.example/admin/structure"}, "id": {box("MD", 1), box("AG", 1)}})
	if st != 200 || !strings.Contains(body, "2 refused") {
		t.Fatalf("bulk refuse: %d", st)
	}
	s = mustStructure(t, a, slug) // refused proposals leave the structure
	for _, code := range []string{"MD", "AG"} {
		if f, found := s.Find(ids[code]); found {
			t.Fatalf("%s still there: %s", code, f.Status)
		}
	}
	// the registrar can't post one
	if st, body, _ := registrar.post("/admin/structure/bulk", url.Values{"do": {"approve"}, "id": {box("LW", 2)}}); st != 200 || !strings.Contains(body, "1 couldn&#39;t be done") {
		t.Fatalf("registrar bulk: %d", st)
	}
}

// Heads in bulk: the registrar proposes three Deans; on the faculties table (Dean pending) the
// VC confirms or declines many at once and the registrar withdraws; then two heads of
// department, which the faculty's Dean confirms from the faculty's page. The tick box is the
// appointment's; a stale one is named in the report, not applied; the bursar gets no bar and
// can't apply one.
func TestWebStructureBulkHeads(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor", "tanyi": "", "asong": "", "ewane": "", "mbah": "", "ngum": ""})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc, bursar := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "vc"), webSession(t, a, slug, "bursar")
	user := func(login string) string { return seedID(slug, "user:"+login).String() }
	ids := map[string]uuid.UUID{}
	for _, code := range []string{"LW", "MD", "AG"} {
		_, _, to := registrar.post("/admin/structure/faculties", url.Values{"nameEn": {"Faculty " + code}, "nameFr": {"Faculté " + code}, "code": {code}, "type": {"faculty"}})
		ids[code] = uuid.MustParse(strings.TrimPrefix(to, "/admin/structure/"))
		if st, _, _ := vc.post("/admin/structure/"+ids[code].String()+"/approve", url.Values{"version": {"1"}}); st != 303 {
			t.Fatalf("approve %s: %d", code, st)
		}
	}
	for code, who := range map[string]string{"LW": "tanyi", "MD": "asong", "AG": "ewane"} {
		if st, _, _ := registrar.post("/admin/structure/heads", url.Values{"unit": {ids[code].String()}, "head": {user(who)}}); st != 303 {
			t.Fatalf("propose %s: %d", code, st)
		}
	}
	pending := func(unit uuid.UUID) *orgunit.Head {
		for _, f := range mustStructure(t, a, slug).Faculties {
			for _, n := range append([]orgunit.Node{f}, f.Departments...) {
				if n.ID == unit {
					return n.Pending
				}
			}
		}
		return nil
	}
	ap := map[string]string{}
	for code, id := range ids {
		ap[code] = pending(id).AppointmentID.String()
	}
	box := func(code string, version int) string { return ap[code] + ":" + strconv.Itoa(version) }

	// who proposed withdraws, the VC decides, the bursar has neither
	if st, body, _ := registrar.get("/admin/structure?dean=pending"); st != 200 || !strings.Contains(body, `id="faculties-bulk"`) ||
		!strings.Contains(body, `value="withdraw"`) || strings.Contains(body, `value="confirm"`) || !strings.Contains(body, `value="`+box("LW", 1)+`" form="faculties-bulk"`) {
		t.Fatalf("registrar: %d", st)
	}
	st, body, _ := vc.get("/admin/structure?dean=pending")
	if st != 200 || !strings.Contains(body, `<form class="c-bulk" id="faculties-bulk" method="post" action="/admin/structure/bulk"`) ||
		!strings.Contains(body, `value="confirm"`) || !strings.Contains(body, "Decline selected") || !strings.Contains(body, `value="`+box("MD", 1)+`" form="faculties-bulk"`) ||
		!strings.Contains(body, `name="back" value="/admin/structure?dean=pending"`) || strings.Contains(body, ids["LW"].String()+":") {
		t.Fatalf("vc: %d", st)
	}
	if st, body, _ := bursar.get("/admin/structure?dean=pending"); st != 200 || strings.Contains(body, `id="faculties-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatalf("bursar sees the bar: %d", st)
	}
	if st, body, _ := bursar.post("/admin/structure/bulk", url.Values{"do": {"confirm"}, "id": {box("AG", 1)}}); st != 200 || !strings.Contains(body, "1 couldn&#39;t be done") {
		t.Fatalf("bursar bulk: %d", st)
	}
	if pending(ids["AG"]) == nil {
		t.Fatal("the bursar confirmed one")
	}

	// confirm LW and MD; MD's version is stale
	st, body, _ = vc.post("/admin/structure/bulk", url.Values{"do": {"confirm"}, "back": {"/admin/structure?dean=pending"}, "id": {box("LW", 1), box("MD", 9)}})
	if st != 200 || !strings.Contains(body, "1 confirmed") || !strings.Contains(body, "1 couldn&#39;t be done") ||
		!strings.Contains(body, "MD · asong Test") || !strings.Contains(body, "It changed since you loaded the page") {
		t.Fatalf("bulk confirm: %d\n%s", st, body)
	}
	s := mustStructure(t, a, slug)
	if f, _ := s.Find(ids["LW"]); f.Head == nil || f.Head.Name != "tanyi Test" {
		t.Fatalf("LW dean: %+v", f.Head)
	}
	if pending(ids["MD"]) == nil {
		t.Fatal("MD confirmed with a stale version")
	}
	// decline needs a reason
	if _, body, _ := vc.post("/admin/structure/bulk", url.Values{"do": {"decline"}, "id": {box("MD", 1)}}); !strings.Contains(body, "Give a reason.") || pending(ids["MD"]) == nil {
		t.Fatal("declined without a reason")
	}
	if st, body, _ := vc.post("/admin/structure/bulk", url.Values{"do": {"decline"}, "reason": {"Not on the senate list"}, "id": {box("MD", 1)}}); st != 200 || !strings.Contains(body, "1 declined") || pending(ids["MD"]) != nil {
		t.Fatalf("bulk decline: %d", st)
	}
	if st, body, _ := registrar.post("/admin/structure/bulk", url.Values{"do": {"withdraw"}, "id": {box("AG", 1)}}); st != 200 || !strings.Contains(body, "1 withdrawn") || pending(ids["AG"]) != nil {
		t.Fatalf("bulk withdraw: %d", st)
	}

	// heads of department: the Dean of LW confirms from the faculty's page
	lw := "/admin/structure/" + ids["LW"].String()
	for code, who := range map[string]string{"CS": "mbah", "EE": "ngum"} {
		if st, _, _ := registrar.post(lw+"/departments", url.Values{"nameEn": {"Dept " + code}, "nameFr": {"Dépt " + code}, "code": {code}}); st != 303 {
			t.Fatalf("department %s: %d", code, st)
		}
		f, _ := mustStructure(t, a, slug).Find(ids["LW"])
		for _, d := range f.Departments {
			if d.Code == code {
				ids[code] = d.ID
			}
		}
		if st, _, _ := registrar.post("/admin/structure/heads", url.Values{"unit": {ids[code].String()}, "head": {user(who)}}); st != 303 {
			t.Fatalf("propose %s: %d", code, st)
		}
		ap[code] = pending(ids[code]).AppointmentID.String()
	}
	if st, body, _ := registrar.get("/admin/structure?tab=departments&head=pending"); st != 200 || !strings.Contains(body, `id="departments-bulk"`) ||
		!strings.Contains(body, `value="`+box("CS", 1)+`" form="departments-bulk"`) || !strings.Contains(body, `value="withdraw"`) {
		t.Fatalf("departments tab: %d", st)
	}
	dean := webSession(t, a, slug, "tanyi")
	if st, body, _ := dean.get(lw + "?head=pending"); st != 200 || !strings.Contains(body, `action="`+lw+`/bulk"`) ||
		!strings.Contains(body, `value="`+box("EE", 1)+`" form="depts-bulk"`) || !strings.Contains(body, `value="confirm"`) {
		t.Fatalf("dean: %d", st)
	}
	if st, body, _ := bursar.get(lw + "?head=pending"); st != 200 || strings.Contains(body, `id="depts-bulk"`) {
		t.Fatalf("bursar on the faculty: %d", st)
	}
	st, body, _ = dean.post(lw+"/bulk", url.Values{"do": {"confirm"}, "back": {lw + "?head=pending"}, "id": {box("CS", 1), box("EE", 4)}})
	if st != 200 || !strings.Contains(body, "1 confirmed") || !strings.Contains(body, "EE · ngum Test") || pending(ids["CS"]) != nil || pending(ids["EE"]) == nil {
		t.Fatalf("dean bulk confirm: %d\n%s", st, body)
	}
	if st, body, _ := registrar.post(lw+"/bulk", url.Values{"do": {"withdraw"}, "id": {box("EE", 1)}}); st != 200 || !strings.Contains(body, "1 withdrawn") || pending(ids["EE"]) != nil {
		t.Fatalf("withdraw on the faculty: %d", st)
	}
}

func mustStructure(t *testing.T, a *App, slug string) orgunit.Structure {
	t.Helper()
	st, err := a.Services().Orgunit.Structure(sessionCtx(t, a, slug), true)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func upload(t *testing.T, b browser, kind, name, content, do string) (int, string, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("_csrf", b.csrf)
	_ = w.WriteField("kind", kind)
	_ = w.WriteField("do", do)
	fw, _ := w.CreateFormFile("file", name)
	_, _ = fw.Write([]byte(content))
	_ = w.Close()
	return b.send("POST", "/admin/structure/import", &buf, w.FormDataContentType(), true)
}
