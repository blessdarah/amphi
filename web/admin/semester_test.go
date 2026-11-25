package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/foundation/calendar"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/web"
	c "unisys/web/components"
)

// render renders a page and fails on any catalogue key left untranslated.
func renderPage(t *testing.T, v web.View, page templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := page.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if i := strings.Index(b.String(), "web.admin."); i >= 0 {
		t.Fatalf("%s: untranslated key near %q", v.Locale, b.String()[i:min(i+60, len(b.String()))])
	}
	return b.String()
}

func want(t *testing.T, html string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func tableAt(t *testing.T, raw string) web.Table {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return web.TableOf(u)
}

func testSemester() semesterPick {
	s := calendar.Semester{ID: uuid.New(), Number: 1, NameEN: "First semester", NameFR: "Premier semestre"}
	return semesterPick{Year: "2026/27", List: []calendar.Semester{s}, Sel: &s}
}

func TestOfferingsRender(t *testing.T) {
	lect := uuid.New()
	capacity := 40
	draft := registration.OfferingView{Offering: registration.Offering{ID: uuid.New(), CourseCode: "CSC201", TitleEN: "Programming II", TitleFR: "Programmation II",
		Group: "G1", Credits: 6, Status: registration.OfferingDraft, Version: 1}}
	approved := registration.OfferingView{Offering: registration.Offering{ID: uuid.New(), CourseCode: "CSC305", TitleEN: "Operating Systems", TitleFR: "Systèmes d’exploitation",
		Group: "G1", Credits: 6, Capacity: &capacity, SeatsTaken: 12, Lecturers: []uuid.UUID{lect}, Slots: []registration.Slot{{Day: 1, Start: 480, End: 600}},
		Status: registration.OfferingApproved, Version: 3}, LecturerNames: map[uuid.UUID]string{lect: "Ernestine Fonkou"}}
	dept := deptChoice{ID: uuid.New(), Code: "CSC", Name: "Computer Science", Faculty: "SC"}
	p := offeringsPage{Sem: testSemester(), Depts: []deptChoice{dept}, Dept: dept, Manage: true,
		All:    []registration.OfferingView{draft, approved},
		Counts: map[string]int{"all": 2, "draft": 1, "approved": 1}}
	p.Form = offeringFormOf(approved, "en")
	base := "/admin/offerings?dept=" + dept.ID.String() + "&semester=" + p.Sem.ID()
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		p.buildTable(v, tableAt(t, base))
		html := renderPage(t, v, offeringsView(v, c.ShellProps{}, p))
		if loc == "en" {
			want(t, html, "Course offerings", "Start from curriculum", "Submit to the Dean", "Needs lecturer", "Ernestine Fonkou",
				"Mon 08:00–10:00", "12 / 40", "Class list", "0 of 1 ready · 1 need a lecturer",
				"only the lecturers and the capacity can change", `name="slotStart" value="08:00"`,
				`class="c-dropdown c-filterbtn"`, "2 offerings match", "1–2 of 2", `class="c-pager"`, `name="semester" value="`+p.Sem.ID()+`"`)
		} else {
			want(t, html, "Offre de cours", "Soumettre au Doyen", "Sans enseignant", "Lun 08:00–10:00", "2 offres correspondent")
		}
	}
	// A lecturer filter: a chip that removes it, tabs that keep it, the drafts left out.
	v := testView(t, "en")
	p.Form = nil
	p.buildTable(v, tableAt(t, base+"&lecturer="+lect.String()+"&q=csc"))
	if len(p.Rows) != 1 || p.Rows[0].CourseCode != "CSC305" {
		t.Fatalf("rows %+v", p.Rows)
	}
	html := renderPage(t, v, offeringsView(v, c.ShellProps{}, p))
	want(t, html, "Lecturer is", "Ernestine Fonkou", "1 offering matches", `aria-label="Remove filter: Lecturer is Ernestine Fonkou"`,
		`href="/admin/offerings?dept=`+dept.ID.String()+`&amp;lecturer=`+lect.String()+`&amp;q=csc&amp;semester=`+p.Sem.ID()+`&amp;show=approved"`,
		`href="/admin/offerings?dept=`+dept.ID.String()+`&amp;q=csc&amp;semester=`+p.Sem.ID()+`"`, // the chip
		`name="lecturer" value="`+lect.String()+`"`, // the search keeps it
		"Monday")
	// A page past the end shows the last one.
	p.buildTable(v, tableAt(t, base+"&page=4"))
	if p.T.Page != 1 || len(p.Rows) != 2 || p.Pager.Prev != "" {
		t.Fatalf("%+v %+v", p.T, p.Pager)
	}
	// The Dean sees approve and return, not the HOD's buttons.
	p.Manage, p.Approve, p.Form = false, true, nil
	p.Counts = map[string]int{"all": 2, "submitted": 2}
	html = renderPage(t, v, offeringsView(v, c.ShellProps{}, p))
	want(t, html, "Approve 2", "Return", "2 offerings are waiting for your approval")
	if strings.Contains(html, "Start from curriculum") || strings.Contains(html, "Assign lecturer") {
		t.Error("the Dean doesn't draft")
	}
}

func TestOfferingFormInput(t *testing.T) {
	f := &offeringForm{Group: "G2", Capacity: "30", Lecturers: []lecturerPick{{ID: uuid.NewString()}},
		Slots: []slotRow{{Day: "2", Start: "08:00", End: "10:00"}, {Day: "5", Start: "14:00", End: "24:00"}}}
	in, bad := f.input()
	if bad != "" || *in.Capacity != 30 || len(in.Lecturers) != 1 || in.Slots[1] != (registration.Slot{Day: 5, Start: 840, End: 1440}) {
		t.Fatalf("%+v %s", in, bad)
	}
	f.Capacity = "many"
	if _, bad := f.input(); bad != "capacity" {
		t.Fatal("capacity")
	}
	f.Capacity, f.Slots = "", []slotRow{{Day: "x", Start: "08:00", End: "09:00"}}
	if _, bad := f.input(); bad != "slots" {
		t.Fatal("slots")
	}
}

func TestWindowRender(t *testing.T) {
	prog, fac := uuid.New(), uuid.New()
	sem := testSemester()
	b := registration.Board{Phase: registration.PhaseRegistration,
		Rows:    []registration.BoardRow{{ProgrammeID: prog, ProgrammeCode: "BSC-CSC", FacultyID: fac, Level: 200, Enrolled: 4, Registered: 1, Draft: 1, NotStarted: 2}},
		Totals:  registration.BoardRow{Enrolled: 4, Registered: 1, Draft: 1, NotStarted: 2},
		Pending: map[registration.ExceptionKind]int{registration.ExceptionLate: 1}}
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		html := renderPage(t, v, windowView(v, c.ShellProps{}, windowPage{Sem: sem, Board: b, Faculties: map[uuid.UUID]string{fac: "SC"}, Pending: 1}))
		if loc == "en" {
			want(t, html, "Registration at a glance", "25%", "BSC-CSC", "Level 200", "c-figure__bar--25", "Who hasn&#39;t registered",
				"2 students haven&#39;t started", "1 late · 0 over-credit")
		}
	}
	until := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	e := registration.ExceptionView{Exception: registration.Exception{ID: uuid.New(), Kind: registration.ExceptionLate, Status: registration.ExceptionPending,
		Reason: "I was in hospital", Version: 1, RequestedAt: until}, Student: registration.StudentRow{Name: "Brenda Asong", Matricule: "25SC0002"}}
	approved := e
	approved.Status, approved.UntilOn = registration.ExceptionApproved, &until
	v := testView(t, "en")
	e.Student.Level = 200
	credit := e
	credit.ID, credit.Kind, credit.Reason, credit.Student = uuid.New(), registration.ExceptionOverCredit, "Final year", registration.StudentRow{Name: "Paul Ewane", Level: 300}
	ex := "/admin/registration/exceptions?semester=" + sem.ID()
	p := exceptionsPage{Sem: sem, Status: "pending", Decide: &decideForm{E: e, Until: "2026-12-01", Errs: map[string]string{"note": "Say why you refuse."}}}
	p.buildTable(v, tableAt(t, ex+"&kind=late"), map[string][]exceptionRow{
		"pending": {{E: e, Decide: true}, {E: credit}}, "approved": {{E: approved}}})
	html := renderPage(t, v, exceptionsView(v, c.ShellProps{}, p))
	want(t, html, "Brenda Asong", "I was in hospital", "Late registration", "Last day to register", "Say why you refuse.", `value="approve"`,
		"Request is", "1 request matches", "1–1 of 1", ">Level 200<",
		`href="/admin/registration/exceptions?semester=`+sem.ID()+`"`,                                   // the chip
		`href="/admin/registration/exceptions?kind=late&amp;semester=`+sem.ID()+`&amp;status=approved"`, // the tab keeps the kind
		`name="kind" value="late"`) // the search keeps it
	if strings.Contains(html, "Paul Ewane") || p.Pending != 2 {
		t.Error("over-credit filtered out")
	}
	p = exceptionsPage{Sem: sem, Status: "approved"}
	p.buildTable(v, tableAt(t, ex+"&status=approved"), map[string][]exceptionRow{"approved": {{E: approved}}})
	html = renderPage(t, v, exceptionsView(v, c.ShellProps{}, p))
	want(t, html, "until 1 Dec", "Approved")

	nr := notRegisteredPage{Sem: sem, Code: "BSC-CSC", Level: 200}
	list := registration.NotRegisteredList{Rows: []registration.NotRegisteredRow{
		{StudentRow: registration.StudentRow{Matricule: "25SC0003", Name: "Joel Tabi", Level: 200}, Blocked: nil},
	}, Total: 30, States: map[string]int{"": 31, registration.StateStarted: 1, registration.StateNotStarted: 30}, Levels: map[int]int{200: 30}}
	nrURL := "/admin/registration/not-registered?level=200&programme=p1&semester=" + sem.ID() + "&state=not_started"
	nr.buildTable(v, tableAt(t, nrURL+"&page=2"), registration.StateNotStarted, list)
	html = renderPage(t, v, notRegisteredView(v, c.ShellProps{}, nr))
	want(t, html, "25SC0003", "Nothing: they can submit", "BSC-CSC · Level 200",
		"Level is", "30 students match", "26–26 of 30", `aria-current="page"`,
		`href="/admin/registration/not-registered?programme=p1&amp;semester=`+sem.ID()+`&amp;state=not_started"`, // the level chip
		`href="/admin/registration/not-registered?level=200&amp;programme=p1&amp;semester=`+sem.ID()+`&amp;state=started"`,
		`href="/admin/registration/not-registered?level=200&amp;programme=p1&amp;semester=`+sem.ID()+`&amp;state=not_started"`, // previous page
		`name="state" value="not_started"`, ">31<")
	for loc, w := range map[string]string{"fr": "30 étudiants correspondent"} {
		v := testView(t, loc)
		nr.buildTable(v, tableAt(t, nrURL), registration.StateNotStarted, list)
		want(t, renderPage(t, v, notRegisteredView(v, c.ShellProps{}, nr)), w, "Niveau")
	}
}

func TestAnnouncementsRender(t *testing.T) {
	dept := uuid.New()
	level := 200
	sent := notification.Sent{Announcement: notification.Announcement{ID: uuid.New(), TitleEN: "Lab closed", TitleFR: "Labo fermé", Status: notification.AnnouncementPublished,
		Audience: notification.Audience{Type: notification.AudienceDepartment, ID: &dept, Level: &level}, Version: 1, PublishedAt: time.Now()}, Reach: 40, Reads: 12}
	labels := map[string]string{"department:" + dept.String(): "Department · Computer Science"}
	retracted := notification.Sent{Announcement: notification.Announcement{ID: uuid.New(), TitleEN: "Exam timetable", Status: notification.AnnouncementRetracted,
		Audience: notification.Audience{Type: notification.AudienceInstitution}, Critical: true, Version: 2, PublishedAt: time.Now()}}
	// A search and an audience filter: the chip, and the other tab keeps both.
	v := testView(t, "en")
	p := announcementsPage{Total: 2, Labels: labels}
	p.buildTable(v, tableAt(t, "/admin/announcements?audience=institution&q=exam"), []notification.Sent{sent, retracted})
	html := renderPage(t, v, announcementsView(v, c.ShellProps{}, p))
	want(t, html, "Exam timetable", "Audience is", "Every student", `href="/admin/announcements?q=exam"`,
		`href="/admin/announcements?audience=institution&amp;q=exam&amp;status=retracted"`, `name="audience" value="institution"`)
	if strings.Contains(html, "Lab closed") {
		t.Error("filtered out")
	}
	p.buildTable(v, tableAt(t, "/admin/announcements?q=nothing"), []notification.Sent{sent, retracted})
	want(t, renderPage(t, v, announcementsView(v, c.ShellProps{}, p)), "No announcement matches")
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		p := announcementsPage{Total: 1, Labels: labels, Retract: &sent}
		p.buildTable(v, tableAt(t, "/admin/announcements?status=published"), []notification.Sent{sent, retracted})
		html := renderPage(t, v, announcementsView(v, c.ShellProps{}, p))
		if loc == "en" {
			want(t, html, "Lab closed", "Department · Computer Science · Level 200", ">40<", ">12<", "Retract “Lab closed”?", "the 40 students",
				"1 announcement matches", "1–1 of 1", `href="/admin/announcements?retract=`+sent.ID.String()+`&amp;status=published"`,
				`href="/admin/announcements?status=published"`, `href="/admin/announcements?priority=critical&amp;status=published"`)
		} else {
			want(t, html, "Labo fermé", "Retirer « Labo fermé » ?", "1 annonce correspond")
		}
		if strings.Contains(html, "Exam timetable") {
			t.Error("the retracted one is on its own tab")
		}
		html = renderPage(t, v, composeView(v, c.ShellProps{}, composePage{Options: []c.Option{{Value: "department:" + dept.String(), Label: "Department · CS"}},
			Levels: levelOptions(v), Form: &composeForm{Errs: map[string]string{"body": "x"}}}))
		want(t, html, `name="titleEn"`, `name="bodyFr"`, `name="critical"`)
	}
	if a, ok := parseAudience("programme:" + dept.String()); !ok || a.Type != notification.AudienceProgramme || *a.ID != dept {
		t.Fatal("programme audience")
	}
	if _, ok := parseAudience("faculty:nope"); ok {
		t.Fatal("bad id")
	}
	if a, ok := parseAudience("institution"); !ok || a.ID != nil {
		t.Fatal("institution")
	}
}

// TestSemesterBulkBars: the offerings, exceptions and announcements tables have tick boxes and a
// bulk bar only for whoever may take the row actions, on the rows they apply to, valued id:version.
func TestSemesterBulkBars(t *testing.T) {
	sem := testSemester()
	dept := deptChoice{ID: uuid.New(), Code: "CSC", Name: "Computer Science", Faculty: "SC"}
	draft := registration.OfferingView{Offering: registration.Offering{ID: uuid.New(), CourseCode: "CSC201", TitleEN: "Programming II", TitleFR: "Programmation II",
		Group: "G1", Status: registration.OfferingDraft, Version: 2}}
	approved := registration.OfferingView{Offering: registration.Offering{ID: uuid.New(), CourseCode: "CSC305", TitleEN: "Operating Systems", TitleFR: "Systèmes",
		Group: "G2", Status: registration.OfferingApproved, Version: 3}}
	submitted := registration.OfferingView{Offering: registration.Offering{ID: uuid.New(), CourseCode: "CSC310", TitleEN: "Networks", TitleFR: "Réseaux",
		Group: "G1", Status: registration.OfferingSubmitted, Version: 1}}
	base := "/admin/offerings?dept=" + dept.ID.String() + "&semester=" + sem.ID()
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		p := offeringsPage{Sem: sem, Depts: []deptChoice{dept}, Dept: dept, Manage: true, All: []registration.OfferingView{draft, approved, submitted},
			Counts: map[string]int{"all": 3, "draft": 1, "approved": 1, "submitted": 1}}
		p.buildTable(v, tableAt(t, base+"&done=deleted&n=1"))
		p.Report = &c.BulkReportProps{Done: "1", Failed: "1", Reasons: []c.BulkFailure{{Name: "CSC305 G2", Why: v.T("web.table.changed")}}}
		html := renderPage(t, v, offeringsView(v, c.ShellProps{}, p))
		want(t, html, `<form class="c-bulk" id="offerings-bulk" method="post" action="/admin/offerings/bulk"`,
			`value="`+c.BulkValue(draft.ID.String(), 2)+`" form="offerings-bulk"`, `value="`+c.BulkValue(approved.ID.String(), 3)+`" form="offerings-bulk"`,
			`name="back" value="/admin/offerings?dept=`+dept.ID.String()+`&amp;semester=`+sem.ID()+`"`, `value="withdraw"`, `value="delete"`, "CSC305 G2")
		if strings.Contains(html, c.BulkValue(submitted.ID.String(), 1)) {
			t.Error("a submitted offering has no row action to bulk")
		}
		if loc == "en" {
			want(t, html, "Withdraw selected", "Delete selected")
		}
		// the Dean (and a reader) gets no bar
		p.Manage, p.Approve = false, true
		p.buildTable(v, tableAt(t, base))
		if html := renderPage(t, v, offeringsView(v, c.ShellProps{}, p)); strings.Contains(html, "c-bulk__check") || strings.Contains(html, `id="offerings-bulk"`) {
			t.Error("the Dean sees the offerings bulk bar")
		}
	}

	late := registration.ExceptionView{Exception: registration.Exception{ID: uuid.New(), Kind: registration.ExceptionLate, Status: registration.ExceptionPending, Version: 4},
		Student: registration.StudentRow{Name: "Brenda Asong", Matricule: "25SC0002"}}
	credit := registration.ExceptionView{Exception: registration.Exception{ID: uuid.New(), Kind: registration.ExceptionOverCredit, Status: registration.ExceptionPending, Version: 1},
		Student: registration.StudentRow{Name: "Paul Ewane", Matricule: "25SC0009"}}
	ex := "/admin/registration/exceptions?semester=" + sem.ID()
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		p := exceptionsPage{Sem: sem, Status: "pending", Until: "2026-12-01"}
		p.buildTable(v, tableAt(t, ex), map[string][]exceptionRow{"pending": {{E: late, Decide: true}, {E: credit}}})
		html := renderPage(t, v, exceptionsView(v, c.ShellProps{}, p))
		want(t, html, `id="exceptions-bulk" method="post" action="/admin/registration/exceptions/bulk"`,
			`value="`+c.BulkValue(late.ID.String(), 4)+`" form="exceptions-bulk"`, `name="until"`, `value="2026-12-01"`, `name="reason"`,
			`value="approve"`, `value="refuse"`, `name="back" value="/admin/registration/exceptions?semester=`+sem.ID()+`"`)
		if strings.Contains(html, c.BulkValue(credit.ID.String(), 1)) {
			t.Error("a request the caller doesn't decide is ticked")
		}
		if loc == "en" {
			want(t, html, "Approve selected", "Refuse selected", "Last day to register (late registrations)")
		}
		// only over-credit requests: no date field
		p.buildTable(v, tableAt(t, ex), map[string][]exceptionRow{"pending": {{E: credit, Decide: true}}})
		if html := renderPage(t, v, exceptionsView(v, c.ShellProps{}, p)); strings.Contains(html, `name="until"`) || !strings.Contains(html, `id="exceptions-bulk"`) {
			t.Error("the last day is only asked for late registrations")
		}
		// nothing the caller decides, or a decided tab: no bar
		p.buildTable(v, tableAt(t, ex), map[string][]exceptionRow{"pending": {{E: late}, {E: credit}}})
		if html := renderPage(t, v, exceptionsView(v, c.ShellProps{}, p)); strings.Contains(html, "c-bulk__check") || strings.Contains(html, `id="exceptions-bulk"`) {
			t.Error("bulk bar without the right")
		}
		p.Status = "approved"
		p.buildTable(v, tableAt(t, ex+"&status=approved"), map[string][]exceptionRow{"approved": {{E: late, Decide: true}}})
		if html := renderPage(t, v, exceptionsView(v, c.ShellProps{}, p)); strings.Contains(html, `id="exceptions-bulk"`) {
			t.Error("bulk bar on a decided tab")
		}
	}

	pub := notification.Sent{Announcement: notification.Announcement{ID: uuid.New(), TitleEN: "Lab closed", TitleFR: "Labo fermé", Status: notification.AnnouncementPublished,
		Audience: notification.Audience{Type: notification.AudienceInstitution}, Version: 5, PublishedAt: time.Now()}}
	gone := notification.Sent{Announcement: notification.Announcement{ID: uuid.New(), TitleEN: "Exam timetable", TitleFR: "Calendrier", Status: notification.AnnouncementRetracted,
		Audience: notification.Audience{Type: notification.AudienceInstitution}, Version: 2, PublishedAt: time.Now()}}
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		p := announcementsPage{Total: 2, CanRetract: map[uuid.UUID]bool{pub.ID: true}}
		p.buildTable(v, tableAt(t, "/admin/announcements?done=sent"), []notification.Sent{pub, gone})
		html := renderPage(t, v, announcementsView(v, c.ShellProps{}, p))
		want(t, html, `id="announcements-bulk" method="post" action="/admin/announcements/bulk"`,
			`value="`+c.BulkValue(pub.ID.String(), 5)+`" form="announcements-bulk"`, `value="retract"`, `name="back" value="/admin/announcements"`)
		if strings.Contains(html, c.BulkValue(gone.ID.String(), 2)) {
			t.Error("a retracted announcement is ticked")
		}
		if loc == "en" {
			want(t, html, "Retract selected")
		}
		p.CanRetract = map[uuid.UUID]bool{}
		p.buildTable(v, tableAt(t, "/admin/announcements"), []notification.Sent{pub, gone})
		if html := renderPage(t, v, announcementsView(v, c.ShellProps{}, p)); strings.Contains(html, `id="announcements-bulk"`) {
			t.Error("bulk bar without the right")
		}
	}
}

func TestStudentPagesRender(t *testing.T) {
	sid := uuid.New()
	born := time.Date(2006, 3, 14, 0, 0, 0, 0, time.UTC)
	prof := student.Profile{Student: student.Student{ID: sid, Matricule: "25SC0001", Level: 200, Status: student.StatusActive, Origin: student.OriginMatriculated},
		Person: student.Person{FamilyName: "Asong", GivenNames: "Brenda", DateOfBirth: &born}}
	req := student.StatusRequest{ID: uuid.New(), StudentID: sid, Kind: student.KindSuspend, Reason: "Misconduct", Status: student.RequestSubmitted, Version: 1, EffectiveOn: born}
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		html := renderPage(t, v, recordView(v, c.ShellProps{}, recordPage{P: prof, R: student.Rights{Request: true}, Requests: []student.StatusRequest{req},
			Request: &statusForm{Errs: map[string]string{}}}))
		if loc == "en" {
			want(t, html, "Brenda Asong", "25SC0001", "New status change", "Suspend", "Misconduct", "Send for approval")
		}
		tb := tableOn(t, "/admin/students/status-requests?kind=suspend&page=2&decide=x", "/admin/students/status-requests", "decide")
		html = renderPage(t, v, requestsView(v, c.ShellProps{}, requestsPage{Status: "submitted", Table: tb,
			Rows:      []requestRow{{Q: req, Student: &prof, R: student.Rights{Approve: true}}},
			Decide:    &requestDecision{Row: requestRow{Q: req, Student: &prof}, Errs: map[string]string{}},
			FilterBar: tb.Filters(v, v.T("web.admin.students.requests_match_one"), 1, web.Filter{Key: "kind", Label: v.T("web.admin.window.col.request"), Options: []web.FilterValue{{Value: "suspend", Label: v.T("web.admin.students.kind.suspend")}}}),
			Pager:     tb.Pager(v, 26, 1)}))
		// the decide link and the dialog's back field keep the filters and the page
		want(t, html, `href="/admin/students/status-requests?decide=`+req.ID.String()+`&amp;kind=suspend&amp;page=2"`,
			`name="back" value="/admin/students/status-requests?kind=suspend&amp;page=2"`, `href="/admin/students/status-requests"`)
		if loc == "en" {
			want(t, html, "Decide", `value="return"`, "Misconduct", "1 request matches", "26–26 of 26")
		}
		html = renderPage(t, v, documentsView(v, c.ShellProps{}, documentsPage{Rows: []student.QueueItem{{Submission: student.Submission{ID: uuid.New(), StudentID: sid, FileID: uuid.New(), Version: 1},
			Matricule: "25SC0001", Name: "Brenda Asong", NameEN: "Birth certificate", NameFR: "Acte de naissance"}}}))
		if loc == "fr" {
			want(t, html, "Acte de naissance", "Accepter")
		}
		html = renderPage(t, v, correctionsView(v, c.ShellProps{}, correctionsPage{Status: "submitted", Decider: true,
			Rows: []correctionRow{{C: student.Correction{ID: uuid.New(), StudentID: sid, Field: "family_name", OldValue: "Asong", NewValue: "Assong", Status: student.CorrectionSubmitted}, Student: &prof}}}))
		if loc == "en" {
			want(t, html, "Family name", "Assong", "Decide")
		}
	}
}

func TestMatriculationRender(t *testing.T) {
	prog := uuid.New()
	cand := student.Candidate{ID: uuid.New(), CandidateInput: student.CandidateInput{Reference: "ADM-1", FamilyName: "Asong", GivenNames: "Brenda", ProgrammeID: prog, Level: 100, EntryYear: 2026},
		Status: student.CandidateReady, LastError: "student.unknown_curriculum"}
	sid := uuid.New()
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		ready := matriculationPage{Status: "ready", Rows: []student.Candidate{cand}, Programmes: map[uuid.UUID]string{prog: "BSC-CSC"},
			Preview: []student.PreviewItem{{CandidateID: cand.ID, Reference: "ADM-1", Matricule: "UBa26SC0001"}, {Reference: "ADM-2", Problem: errors.New("x")}}}
		ready.readyBulk(v)
		html := renderPage(t, v, matriculationView(v, c.ShellProps{}, ready))
		if loc == "en" {
			want(t, html, "Brenda Asong", "BSC-CSC", "UBa26SC0001", "Matriculate 1", "Preview matricules", `name="id"`)
		}
		html = renderPage(t, v, matriculationView(v, c.ShellProps{}, matriculationPage{Status: "ready", Outcomes: []student.BatchItem{
			{Reference: "ADM-1", Outcome: "matriculated", Matricule: "UBa26SC0001", StudentID: &sid}, {Reference: "ADM-2", Outcome: "failed", Err: student.ErrNoFormat}}}))
		if loc == "en" {
			want(t, html, "Batch finished", "Matriculated", "Failed", "Set the institution", "/admin/students/"+sid.String())
		}
		html = renderPage(t, v, studentImportView(v, c.ShellProps{}, studentImport{Kind: "migration", Columns: student.MigrationColumns}))
		if loc == "en" {
			want(t, html, "Import existing students", "keep their matricules", `name="skip"`)
		}
	}
}
