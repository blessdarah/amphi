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
	if strings.Contains(html, "c-bulk") {
		t.Error("tick boxes without the bar")
	}
	p.Table = tb
	p.Bulk = &c.BulkProps{Form: "ready-form", Action: "/admin/matriculation/preview", Hidden: tb.Bulk(v), Selected: v.T("web.table.selected"),
		ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{{Label: v.T("web.admin.matriculation.preview"), Value: "preview"}}}
	html = renderPage(t, v, matriculationView(v, c.ShellProps{}, p))
	want(t, html, "1 person matches", "1–1 of 1", `href="/admin/matriculation?programme=`+prog.String()+`"`,
		`<form class="c-bulk" id="ready-form" method="post" action="/admin/matriculation/preview"`,
		`value="`+c.BulkValue(p.Rows[0].ID.String(), 0)+`" form="ready-form" aria-label="Select Brenda Ngwa"`,
		`class="c-bulk__box c-bulk__all" type="checkbox" form="ready-form"`, `name="do" value="preview"`, "Preview matricules",
		`action="/admin/matriculation"`)
	// the bar's form is in the footer, after the search: no form wraps the table
	if i, j := strings.Index(html, `id="ready-form"`), strings.Index(html, `role="search"`); i < 0 || j < 0 || i < j {
		t.Error("the search is nested in the preview form")
	}
	// the preview reads both the tick boxes' id:version and the preview's own ids
	id := uuid.New()
	r := httptest.NewRequest("POST", "/admin/matriculation/preview", strings.NewReader(url.Values{"id": {id.String() + ":3", id.String(), "x"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := chosen(r); len(got) != 2 || got[0] != id || got[1] != id {
		t.Errorf("chosen: %v", got)
	}
}

// The queues' bulk bars (Paper "09 Tables"): only for who may take the action, on the tab it
// applies to, with tick boxes "id:version" on the rows it applies to.
func TestStudentQueuesBulk(t *testing.T) {
	v := testView(t, "en")
	prof := &student.Profile{Student: student.Student{Matricule: "26SC0001"}}
	prof.Person.GivenNames, prof.Person.FamilyName = "Brenda", "Ngwa"

	// status changes: the Vice-Dean decides on Submitted, the Registrar records on Approved
	sub := requestRow{Q: student.StatusRequest{ID: uuid.New(), Kind: student.KindSuspend, Status: student.RequestSubmitted, Version: 2}, Student: prof}
	tb := tableOn(t, "/admin/students/status-requests?kind=suspend", "/admin/students/status-requests", "decide")
	p := requestsPage{Status: "submitted", Rows: []requestRow{sub}, Table: tb}
	p.requestsBulk(v)
	if p.Bulk != nil {
		t.Fatal("a bar without the right to decide")
	}
	if html := renderPage(t, v, requestsView(v, c.ShellProps{}, p)); strings.Contains(html, "c-bulk") {
		t.Fatal("tick boxes without the right to decide")
	}
	p.Rows[0].R.Approve = true
	p.requestsBulk(v)
	html := renderPage(t, v, requestsView(v, c.ShellProps{}, p))
	want(t, html, `<form class="c-bulk" id="requests-bulk" method="post" action="/admin/students/status-requests/bulk"`,
		`name="back" value="/admin/students/status-requests?kind=suspend"`, `value="`+sub.Q.ID.String()+`:2" form="requests-bulk"`,
		`name="do" value="approve"`, `name="do" value="return"`, `name="do" value="reject"`, "Return selected", "Refuse selected", `name="reason"`)
	rec := requestRow{Q: student.StatusRequest{ID: uuid.New(), Kind: student.KindSuspend, Status: student.RequestApproved, Version: 3}, Student: prof,
		R: student.Rights{Approve: true}}
	p = requestsPage{Status: "approved", Rows: []requestRow{rec}, Table: tb}
	if p.requestsBulk(v); p.Bulk != nil {
		t.Fatal("the Vice-Dean records")
	}
	p.Rows[0].R = student.Rights{Record: true}
	p.requestsBulk(v)
	html = renderPage(t, v, requestsView(v, c.ShellProps{}, p))
	want(t, html, `value="`+rec.Q.ID.String()+`:3" form="requests-bulk"`, `name="do" value="record"`, "Record selected")
	p = requestsPage{Status: "all", Rows: []requestRow{rec}, Table: tb}
	if p.requestsBulk(v); p.Bulk != nil {
		t.Fatal("a bar on the All tab")
	}

	// corrections: the Submitted tab, for who decides them
	cor := correctionRow{C: student.Correction{ID: uuid.New(), Field: "family_name", NewValue: "Achu", Status: student.CorrectionSubmitted, Version: 4}, Student: prof}
	cp := correctionsPage{Status: "submitted", Rows: []correctionRow{cor}, Table: tableOn(t, "/admin/students/corrections", "/admin/students/corrections")}
	if cp.correctionsBulk(v); cp.Bulk != nil {
		t.Fatal("a bar for who doesn't decide")
	}
	cp.Decider = true
	cp.correctionsBulk(v)
	html = renderPage(t, v, correctionsView(v, c.ShellProps{}, cp))
	want(t, html, `action="/admin/students/corrections/bulk"`, `value="`+cor.C.ID.String()+`:4" form="corrections-bulk"`,
		`name="do" value="approve"`, `name="do" value="ask"`, `name="do" value="reject"`)
	cp = correctionsPage{Status: "approved", Decider: true, Rows: []correctionRow{cor}}
	if cp.correctionsBulk(v); cp.Bulk != nil {
		t.Fatal("a bar on the Approved tab")
	}

	// documents: the queue is only what the caller may review
	doc := student.QueueItem{Submission: student.Submission{ID: uuid.New(), Version: 5}, Matricule: "26SC0001", Name: "Brenda Ngwa", NameEN: "Birth certificate"}
	dp := documentsPage{Table: tableOn(t, "/admin/students/documents?q=26", "/admin/students/documents", "reject")}
	if dp.documentsBulk(v); dp.Bulk != nil {
		t.Fatal("a bar on an empty queue")
	}
	dp.Rows = []student.QueueItem{doc}
	dp.documentsBulk(v)
	dp.Report = &c.BulkReportProps{Done: "1 document accepted", Failed: "1 couldn't be done",
		Reasons: []c.BulkFailure{{Name: "26SC0002 · Joel Tabi · Birth certificate", Why: v.T("web.table.changed")}}}
	html = renderPage(t, v, documentsView(v, c.ShellProps{}, dp))
	want(t, html, `action="/admin/students/documents/bulk"`, `value="`+doc.ID.String()+`:5" form="documents-bulk"`,
		`aria-label="Select Brenda Ngwa · Birth certificate"`, `name="do" value="accept"`, "Reject selected",
		"26SC0002 · Joel Tabi · Birth certificate", "It changed since you loaded the page")
}
