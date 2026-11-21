package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/me"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/platform/i18n"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

func testView(t *testing.T, locale string) web.View {
	t.Helper()
	r := httptest.NewRequest("GET", "/home", nil)
	return web.NewView(r.WithContext(i18n.WithLocale(context.Background(), locale)), "web.home.title")
}

func TestMainRole(t *testing.T) {
	if mainRole(me.Me{}) != nil || mainRole(me.Me{Roles: []me.Role{{Role: "student"}}}) != nil {
		t.Fatal("no role: a lecturer's home")
	}
	got := mainRole(me.Me{Roles: []me.Role{{Role: "hod"}, {Role: "dean"}, {Role: "registrar"}}})
	if got == nil || got.Role != "registrar" {
		t.Fatalf("%+v", got)
	}
	if got := mainRole(me.Me{Roles: []me.Role{{Role: "hod"}, {Role: "someday_role"}}}); got.Role != "hod" {
		t.Fatalf("%+v", got)
	}
}

// The glance band follows the role's unit: the university, a faculty, a department, or my teaching.
func TestGlance(t *testing.T) {
	v := testView(t, "en")
	sc, csc, arts := uuid.New(), uuid.New(), uuid.New()
	st := orgunit.Structure{Faculties: []orgunit.Node{
		{Unit: orgunit.Unit{ID: sc, Type: orgunit.TypeFaculty, Status: orgunit.StatusActive, NameEN: "Faculty of Science"}, Students: 40, Programmes: 3,
			Departments: []orgunit.Node{{Unit: orgunit.Unit{ID: csc, Type: orgunit.TypeDepartment, Status: orgunit.StatusActive}, Programmes: 2, Courses: 1}}},
		{Unit: orgunit.Unit{ID: arts, Type: orgunit.TypeFaculty, Status: orgunit.StatusProposed}, Students: 99}}}
	h := &handlers{}
	now := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)

	g := h.glance(v, &me.Role{Role: "registrar", Scope: "institution"}, st, nil, dash.Term{}, now)
	if g.Title != "University at a glance" || g.Figures[0].Value != "40" || g.Figures[0].Note != "1 faculty · 1 department" || !g.Figures[1].Soon {
		t.Fatalf("institution: %+v", g)
	}
	g = h.glance(v, &me.Role{Role: "dean", Scope: "faculty", Unit: &me.Unit{ID: sc, NameEN: "Faculty of Science"}}, st, &sc, dash.Term{}, now)
	if g.Title != "Faculty of Science at a glance" || g.Figures[0].Value != "40" || g.Figures[0].Note != "1 department · 3 programmes" {
		t.Fatalf("faculty: %+v", g)
	}
	g = h.glance(v, &me.Role{Role: "hod", Scope: "department", Unit: &me.Unit{ID: csc, NameEN: "Computer Science"}}, st, &csc, dash.Term{}, now)
	if g.Figures[0].Label != "Programmes" || g.Figures[0].Value != "2" || g.Figures[0].Note != "1 course" {
		t.Fatalf("department: %+v", g)
	}
	g = h.glance(v, nil, st, nil, dash.Term{}, now)
	if g.Title != "My teaching at a glance" || len(g.Figures) != 4 {
		t.Fatalf("lecturer: %+v", g)
	}
	for _, f := range g.Figures {
		if !f.Soon || f.Value != "—" {
			t.Fatalf("teaching isn't built yet, so nothing is invented: %+v", f)
		}
	}
	if fac := facultyOf(st, csc); fac == nil || *fac != sc {
		t.Fatal("a department's faculty")
	}
}

func TestHomeRenders(t *testing.T) {
	v := testView(t, "fr")
	var b strings.Builder
	p := homePage{Today: "jeudi 19 novembre 2026", Greeting: "Bonjour, Samuel", Sub: "Registraire",
		Glance:    c.GlanceProps{Title: "L’université en bref"},
		Tasks:     []c.TaskRowProps{{Title: "Confirmer Doyen · Faculté des sciences", Href: "/admin/structure/x"}},
		Deadlines: []c.DateRowProps{{Month: "NOV", Day: "30", Title: "Saisie du contrôle continu : clôture"}}}
	if err := homeView(v, c.ShellProps{Brand: "UBA"}, p).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Bonjour, Samuel", "En attente de vous", `href="/admin/structure/x"`, "Échéances des deux semaines",
		"Activité récente", "Ouvrir la boîte"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(b.String(), "c-panel") {
		t.Error("Home has the rail only")
	}
}
