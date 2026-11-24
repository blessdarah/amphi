//go:build integration

package web

import (
	"net/url"
	"strings"
	"testing"
)

// Home (A-22 Paper P6-22 for staff, S02 for students): "/" is everyone's way in; a student gets
// the student Home, staff go on to /home, built around their main role's unit.
func TestWebHome(t *testing.T) {
	a := integrationApp(t)
	const slug = "uba" // the seeded school: students, a Dean and HODs (read only, except the language, put back)
	anon := browser{t: t, a: a, host: slug + ".localhost"}
	if st, _, to := anon.get("/"); st != 302 || to != "/auth/login?next=%2F" {
		t.Fatalf("anonymous: %d %s", st, to)
	}

	// A student: their own Home, never the staff one.
	student := webSession(t, a, slug, "student01")
	st, body, _ := student.get("/")
	if st != 200 || !strings.Contains(body, "Today’s classes") || !strings.Contains(body, "Announcements") ||
		!strings.Contains(body, `action="/me/language"`) || strings.Contains(body, "c-rail") {
		t.Fatalf("student: %d %s", st, body)
	}
	if st, _, to := student.get("/home"); st != 303 || to != "/" {
		t.Fatalf("student on the staff home: %d %s", st, to)
	}
	// A hold shows first (student50 has paid nothing).
	if st, body, _ := webSession(t, a, slug, "student50").get("/"); st != 200 || !strings.Contains(body, " on hold") { // the hold banner (M17)
		t.Fatalf("hold: %d", st)
	}
	// The language switch saves the preference, then comes back.
	if st, _, to := student.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/"}}); st != 303 || to != "/" {
		t.Fatalf("language: %d %s", st, to)
	}
	if _, body, _ := student.get("/"); !strings.Contains(body, `lang="fr"`) || !strings.Contains(body, "Cours du jour") {
		t.Fatal("in French")
	}
	if st, _, _ := student.post("/me/language", url.Values{"lang": {""}, "next": {"/"}}); st != 303 {
		t.Fatalf("language back: %d", st)
	}

	// Staff: "/" goes on to /home, shaped by the role.
	registrar := webSession(t, a, slug, "registrar")
	if st, _, to := registrar.get("/"); st != 303 || to != "/home" {
		t.Fatalf("registrar /: %d %s", st, to)
	}
	st, body, _ = registrar.get("/home")
	if st != 200 || !strings.Contains(body, "University at a glance") || !strings.Contains(body, "Registrar · Whole university") ||
		!strings.Contains(body, "Waiting on you") || !strings.Contains(body, "Deadlines this fortnight") ||
		!strings.Contains(body, `href="/home" aria-current="page"`) || strings.Contains(body, "c-panel") {
		t.Fatalf("registrar: %d %s", st, body)
	}
	if st, body, _ := webSession(t, a, slug, "dean_sc").get("/home"); st != 200 || !strings.Contains(body, "Faculty of Science at a glance") ||
		!strings.Contains(body, "Dean · Faculty of Science") {
		t.Fatalf("dean: %d %s", st, body)
	}
	if st, body, _ := webSession(t, a, slug, "hod_csc").get("/home"); st != 200 || !strings.Contains(body, "Head of Department") ||
		!strings.Contains(body, "c-figure__label\">Programmes") {
		t.Fatalf("hod: %d %s", st, body)
	}
}
