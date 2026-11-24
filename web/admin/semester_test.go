package admin

import (
	"context"
	"errors"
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
	p := offeringsPage{Sem: testSemester(), Depts: []deptChoice{dept}, Dept: dept, Manage: true, Show: "all",
		All: []registration.OfferingView{draft, approved}, Rows: []registration.OfferingView{draft, approved},
		Counts: map[string]int{"all": 2, "draft": 1, "approved": 1}}
	p.Form = offeringFormOf(approved, "en")
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		html := renderPage(t, v, offeringsView(v, c.ShellProps{}, p))
		if loc == "en" {
			want(t, html, "Course offerings", "Start from curriculum", "Submit to the Dean", "Needs lecturer", "Ernestine Fonkou",
				"Mon 08:00–10:00", "12 / 40", "Class list", "0 of 1 ready · 1 need a lecturer",
				"only the lecturers and the capacity can change", `name="slotStart" value="08:00"`)
		} else {
			want(t, html, "Offre de cours", "Soumettre au Doyen", "Sans enseignant", "Lun 08:00–10:00")
		}
	}
	// The Dean sees approve and return, not the HOD's buttons.
	p.Manage, p.Approve, p.Form = false, true, nil
	p.Counts = map[string]int{"all": 2, "submitted": 2}
	v := testView(t, "en")
	html := renderPage(t, v, offeringsView(v, c.ShellProps{}, p))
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
	p := exceptionsPage{Sem: sem, Status: "pending", Rows: []exceptionRow{{E: e, Decide: true}, {E: approved}},
		Decide: &decideForm{E: e, Until: "2026-12-01", Errs: map[string]string{"note": "Say why you refuse."}}}
	html := renderPage(t, v, exceptionsView(v, c.ShellProps{}, p))
	want(t, html, "Brenda Asong", "I was in hospital", "Late registration", "until 1 Dec", "Last day to register", "Say why you refuse.", `value="approve"`)
	nr := notRegisteredPage{Sem: sem, Code: "BSC-CSC", Level: 200, Rows: []registration.NotRegisteredRow{
		{StudentRow: registration.StudentRow{Matricule: "25SC0003", Name: "Joel Tabi", Level: 200}, Blocked: nil},
	}}
	html = renderPage(t, v, notRegisteredView(v, c.ShellProps{}, nr))
	want(t, html, "25SC0003", "Nothing: they can submit", "BSC-CSC · Level 200")
}

func TestAnnouncementsRender(t *testing.T) {
	dept := uuid.New()
	level := 200
	sent := notification.Sent{Announcement: notification.Announcement{ID: uuid.New(), TitleEN: "Lab closed", TitleFR: "Labo fermé", Status: notification.AnnouncementPublished,
		Audience: notification.Audience{Type: notification.AudienceDepartment, ID: &dept, Level: &level}, Version: 1, PublishedAt: time.Now()}, Reach: 40, Reads: 12}
	labels := map[string]string{"department:" + dept.String(): "Department · Computer Science"}
	for _, loc := range []string{"en", "fr"} {
		v := testView(t, loc)
		html := renderPage(t, v, announcementsView(v, c.ShellProps{}, announcementsPage{Sent: []notification.Sent{sent}, Labels: labels, Retract: &sent}))
		if loc == "en" {
			want(t, html, "Lab closed", "Department · Computer Science · Level 200", ">40<", ">12<", "Retract “Lab closed”?", "the 40 students")
		} else {
			want(t, html, "Labo fermé", "Retirer « Labo fermé » ?")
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
		html := renderPage(t, v, matriculationView(v, c.ShellProps{}, matriculationPage{Status: "ready", Rows: []student.Candidate{cand}, Programmes: map[uuid.UUID]string{prog: "BSC-CSC"},
			Preview: []student.PreviewItem{{CandidateID: cand.ID, Reference: "ADM-1", Matricule: "UBa26SC0001"}, {Reference: "ADM-2", Problem: errors.New("x")}}}))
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
