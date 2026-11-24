package admin

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/student"
	"unisys/web"
	c "unisys/web/components"
)

func tableOn(t *testing.T, raw, path string, oneOff ...string) web.Table {
	t.Helper()
	return listTable(httptest.NewRequest("GET", raw, nil), path, oneOff...)
}

// The records table (Paper "09 Tables"): tabs with counts and search keep the other filters, the
// chips remove one, and the pager moves between pages.
func TestStudentsRender(t *testing.T) {
	prog := uuid.New()
	tb := tableOn(t, "/admin/students?status=active&level=200&page=2&done=1", "/admin/students")
	rows := []student.Listed{{Student: student.Student{ID: uuid.New(), Matricule: "26SC0001", ProgrammeID: prog, Level: 200, Status: student.StatusActive},
		FamilyName: "Ngwa", GivenNames: "Brenda"}}
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		p := studentsPage{Rows: rows, Programmes: map[uuid.UUID]string{prog: "BSC-CSC"},
			Tabs: []c.Tab{{Label: v.T("web.admin.students.tab.all"), Href: tb.Href("status", ""), Count: "60"},
				{Label: v.T("web.admin.students.status.active"), Href: tb.Href("status", "active"), Count: "52", Active: true}},
			Search: c.SearchProps{Action: tb.Path, Placeholder: v.T("web.admin.students.search"), Hidden: tb.Keep("q")},
			FilterBar: tb.Filters(v, v.T("web.admin.students.match"), 52,
				web.Filter{Key: "programme", Label: v.T("web.admin.window.col.programme"), Options: []web.FilterValue{{Value: prog.String(), Label: "BSC-CSC", Count: 52}}},
				web.Filter{Key: "level", Label: v.T("web.admin.window.col.level"), Options: []web.FilterValue{{Value: "200", Label: "200", Count: 52}}}),
			Pager: tb.Pager(v, 52, 25)}
		html := renderPage(t, v, studentsView(v, c.ShellProps{}, p))
		want(t, html, "Brenda Ngwa", "BSC-CSC", `class="c-filterbar"`, `class="c-pager"`,
			`href="/admin/students?level=200"`,                         // the All tab keeps the level and goes back to page 1
			`name="level" value="200"`, `name="status" value="active"`, // the search keeps the filters
			`href="/admin/students?level=200&amp;page=3&amp;status=active"`,
			`href="/admin/students?status=active"`, // the level chip's remove link
			`href="/admin/students?level=200&amp;programme=`+prog.String()+`&amp;status=active"`)
		if loc == "en" {
			want(t, html, "52 students match", "26–50 of 52", "Level is")
		} else {
			want(t, html, "52 étudiants correspondent", "26–50 sur 52")
		}
		if strings.Contains(html, "done=1") {
			t.Error("the notice follows the links")
		}
	}
}

func TestListTableHelpers(t *testing.T) {
	tb := tableOn(t, "/admin/students/corrections/x/decide?status=approved&page=2&decide=abc", "/admin/students/corrections", "decide")
	if got := here(tb); got != "/admin/students/corrections?page=2&status=approved" {
		t.Fatal(got)
	}
	if got := openOn(tb, "decide", "id1"); got != "/admin/students/corrections?decide=id1&page=2&status=approved" {
		t.Fatal(got)
	}
	fitPage(&tb, 10)
	if tb.Page != 1 {
		t.Fatal(tb.Page)
	}
	// a failed dialog post goes back to the page it came from, with the dialog open
	r := httptest.NewRequest("POST", "/admin/students/corrections/x/decide", strings.NewReader(url.Values{"back": {"/admin/students/corrections?page=2&status=approved"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := backTo(r, "/admin/students/corrections", "decide", "id1"); got != "/admin/students/corrections?decide=id1&page=2&status=approved" || r.URL.Query().Get("page") != "2" {
		t.Fatal(got)
	}
	// another page's back is ignored
	r = httptest.NewRequest("POST", "/x", strings.NewReader("back=%2Fadmin%2Fother%3Fpage%3D3"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := backTo(r, "/admin/students/documents", "", ""); got != "/admin/students/documents" {
		t.Fatal(got)
	}
}

func TestReadyListRender(t *testing.T) {
	prog := uuid.New()
	tb := tableOn(t, "/admin/matriculation/preview", "/admin/matriculation")
	v := testView(t, "en")
	p := matriculationPage{Status: "ready", Programmes: map[uuid.UUID]string{prog: "BSC-CSC"},
		Rows:   []student.Candidate{{ID: uuid.New(), CandidateInput: student.CandidateInput{Reference: "ADM-1", FamilyName: "Ngwa", GivenNames: "Brenda", ProgrammeID: prog, Level: 100}}},
		Tabs:   []c.Tab{{Label: "Ready", Href: tb.Href("status", ""), Active: true}},
		Search: c.SearchProps{Action: tb.Path, Placeholder: v.T("web.admin.matriculation.search"), Hidden: tb.Keep("q")},
		FilterBar: tb.Filters(v, v.T("web.admin.matriculation.match_one"), 1,
			web.Filter{Key: "programme", Label: v.T("web.admin.window.col.programme"), Options: []web.FilterValue{{Value: prog.String(), Label: "BSC-CSC", Count: 1}}}),
		Pager: tb.Pager(v, 1, 1)}
	html := renderPage(t, v, matriculationView(v, c.ShellProps{}, p))
	want(t, html, "1 person matches", "1–1 of 1", `href="/admin/matriculation?programme=`+prog.String()+`"`,
		`form="ready-form"`, `id="ready-form"`, `action="/admin/matriculation"`)
	// the search form isn't inside the preview form
	if i, j := strings.Index(html, `id="ready-form"`), strings.Index(html, `role="search"`); i < 0 || j < 0 || !strings.Contains(html[i:j], "</form>") {
		t.Error("the search is nested in the preview form")
	}
}
