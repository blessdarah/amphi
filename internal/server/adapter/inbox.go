package adapter

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/inbox"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/rules"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/platform/i18n"
)

// The Inbox's sources (A-22): one per decision step. Unlike the other adapters they call the
// modules' services, as the caller, so each module's own access rules decide what the caller
// sees. Names come from the directories, in a read transaction of their own.

// InboxModules are the services and directories the sources read.
type InboxModules struct {
	Tx           ReadTx
	Units        *orgunit.Service
	UnitDir      *orgunit.Directory
	Roles        *roles.Service
	Curricula    *curriculum.Service
	ProgrammeDir *programme.Directory
	Rules        *rules.Service
	Students     *student.Service
	StudentDir   *student.Directory
	Registration *registration.Service
	CalendarDir  *calendar.Directory
	Payments     *payment.Service
	Marks        *marks.Service
	Results      *results.Service
	Transcripts  *transcript.Service
}

// ReadTx runs fn in a read transaction (database.DB).
type ReadTx interface {
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// InboxSources is every decision step, in the order the Inbox asks them.
func InboxSources(m InboxModules) []inbox.Source {
	return []inbox.Source{
		src(inbox.KindFacultyProposal, m.facultyProposals),
		src(inbox.KindHeadAppointment, m.headAppointments),
		src(inbox.KindCurriculum, m.curricula),
		src(inbox.KindAcademicRules, m.academicRules),
		src(inbox.KindOfferings, m.offerings),
		src(inbox.KindStatusRequest, m.statusRequests(student.RequestSubmitted, inbox.KindStatusRequest)),
		src(inbox.KindStatusRecord, m.statusRequests(student.RequestApproved, inbox.KindStatusRecord)),
		src(inbox.KindRecordCorrection, m.corrections),
		src(inbox.KindStudentDocument, m.documents),
		src(inbox.KindLateRegistration, m.exceptions(registration.ExceptionLate, inbox.KindLateRegistration)),
		src(inbox.KindOverCredit, m.exceptions(registration.ExceptionOverCredit, inbox.KindOverCredit)),
		src(inbox.KindSlipCheck, m.slips(payment.SlipPending, inbox.KindSlipCheck)),
		src(inbox.KindSlipApproval, m.slips(payment.SlipConfirmed, inbox.KindSlipApproval)),
		src(inbox.KindMarksSheet, m.marksSheets),
		src(inbox.KindDeliberation, m.deliberations),
		src(inbox.KindDocumentRequest, m.documentRequests),
		src(inbox.KindGradeAppeal, m.gradeAppeals),
		src(inbox.KindResitSheet, m.resitSheets),
	}
}

type source struct {
	kind inbox.Kind
	fn   func(context.Context) ([]inbox.Item, error)
}

func src(k inbox.Kind, fn func(context.Context) ([]inbox.Item, error)) inbox.Source {
	return source{k, fn}
}

func (s source) Kind() inbox.Kind                                  { return s.kind }
func (s source) Waiting(ctx context.Context) ([]inbox.Item, error) { return s.fn(ctx) }

const inboxLimit = 200

func ptr[T any](v T) *T { return &v }

// unitNames names units in the caller's language.
func (m InboxModules) unitNames(ctx context.Context, ids []uuid.UUID) map[uuid.UUID]orgunit.Unit {
	out := map[uuid.UUID]orgunit.Unit{}
	_ = m.Tx.ReadTx(ctx, func(ctx context.Context) error {
		us, err := m.UnitDir.Units(ctx, ids)
		if err == nil {
			out = us
		}
		return err
	})
	return out
}

// holders names students: "Ndi Clovis Tamfu" and their matricule.
func (m InboxModules) holders(ctx context.Context, ids []uuid.UUID) map[uuid.UUID]student.Holder {
	out := map[uuid.UUID]student.Holder{}
	_ = m.Tx.ReadTx(ctx, func(ctx context.Context) error {
		for _, id := range ids {
			if _, seen := out[id]; seen {
				continue
			}
			if h, err := m.StudentDir.Holder(ctx, id); err == nil {
				out[id] = h
			}
		}
		return nil
	})
	return out
}

func (m InboxModules) facultyProposals(ctx context.Context) ([]inbox.Item, error) {
	if !m.Units.CanApprove(ctx) {
		return nil, nil
	}
	page, err := m.Units.ListFaculties(ctx, orgunit.Filter{Status: ptr(orgunit.StatusProposed)}, inboxLimit)
	if err != nil {
		return nil, err
	}
	loc := i18n.LocaleFrom(ctx)
	out := make([]inbox.Item, 0, len(page.Items))
	for _, u := range page.Items {
		out = append(out, inbox.Item{Kind: inbox.KindFacultyProposal, ID: u.ID, Version: u.Version, Subject: u.Name(loc),
			Detail: string(u.Type), Reference: u.Code, From: u.ProposedBy, Since: u.CreatedAt, Href: "/admin/structure?show=proposed"})
	}
	return out, nil
}

func (m InboxModules) headAppointments(ctx context.Context) ([]inbox.Item, error) {
	as, err := m.Roles.Appointments(ctx, roles.AppointmentFilter{ToDecide: true}, inboxLimit)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(as))
	for _, a := range as {
		ids = append(ids, a.UnitID)
	}
	units := m.unitNames(ctx, ids)
	loc := i18n.LocaleFrom(ctx)
	out := make([]inbox.Item, 0, len(as))
	for _, a := range as {
		u, unit := units[a.UnitID], a.UnitID
		out = append(out, inbox.Item{Kind: inbox.KindHeadAppointment, ID: a.ID, Version: a.Version, Subject: a.Name(),
			Detail: a.Role + " · " + u.Name(loc), Reference: u.Code, Scope: &unit, From: &a.ProposedBy, Since: a.CreatedAt,
			Href: "/admin/structure/" + facultyOf(u).String()})
	}
	return out, nil
}

// facultyOf is the faculty page a unit shows on: itself, or its parent for a department.
func facultyOf(u orgunit.Unit) uuid.UUID {
	if u.Type == orgunit.TypeDepartment && u.ParentID != nil {
		return *u.ParentID
	}
	return u.ID
}

func (m InboxModules) curricula(ctx context.Context) ([]inbox.Item, error) {
	vs, err := m.Curricula.Waiting(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	codes := map[uuid.UUID]string{}
	_ = m.Tx.ReadTx(ctx, func(ctx context.Context) error {
		for _, v := range vs {
			if p, err := m.ProgrammeDir.Get(ctx, v.ProgrammeID); err == nil {
				codes[v.ProgrammeID] = p.Code
			}
		}
		return nil
	})
	out := make([]inbox.Item, 0, len(vs))
	for _, v := range vs {
		dept := v.DepartmentID
		out = append(out, inbox.Item{Kind: inbox.KindCurriculum, ID: v.ID, Version: v.Version.Version, Subject: codes[v.ProgrammeID] + " " + v.Label(),
			Detail: string(curriculum.StageOf(v.Status)), Reference: codes[v.ProgrammeID], Scope: &dept, From: v.SubmittedBy,
			Since: lastStep(v.Version), Href: "/v1/curricula/" + v.ID.String()})
	}
	return out, nil
}

// lastStep is when a version reached its current stage: its newest decision, else its submission.
func lastStep(v curriculum.Version) time.Time {
	if n := len(v.Decisions); n > 0 {
		return v.Decisions[n-1].At
	}
	return inbox.Since(v.SubmittedAt, v.UpdatedAt)
}

func (m InboxModules) academicRules(ctx context.Context) ([]inbox.Item, error) {
	if !m.Rules.CanApprove(ctx) {
		return nil, nil
	}
	page, err := m.Rules.List(ctx, rules.Filter{Status: ptr(rules.StatusPending)}, inboxLimit)
	if err != nil {
		return nil, err
	}
	var faculties []uuid.UUID
	for _, v := range page.Items {
		if v.FacultyID != nil {
			faculties = append(faculties, *v.FacultyID)
		}
	}
	units := m.unitNames(ctx, faculties)
	loc := i18n.LocaleFrom(ctx)
	out := make([]inbox.Item, 0, len(page.Items))
	for _, v := range page.Items {
		subject := strconv.Itoa(v.FromYear) + "/" + strconv.Itoa((v.FromYear+1)%100)
		if v.FacultyID != nil {
			subject = units[*v.FacultyID].Name(loc) + " · " + subject
		}
		detail := ""
		for i, s := range v.Changes {
			if i > 0 {
				detail += ", "
			}
			detail += string(s)
		}
		out = append(out, inbox.Item{Kind: inbox.KindAcademicRules, ID: v.ID, Version: v.Version.Version, Subject: subject,
			Detail: detail, Scope: v.FacultyID, From: v.ProposedBy, Since: inbox.Since(v.ProposedAt, v.UpdatedAt),
			Href: "/admin/rules/" + v.ID.String()})
	}
	return out, nil
}

// semesters are this academic year's semesters (offerings and registration exceptions belong to one).
func (m InboxModules) semesters(ctx context.Context) []calendar.Semester {
	var out []calendar.Semester
	_ = m.Tx.ReadTx(ctx, func(ctx context.Context) error {
		y, err := m.CalendarDir.CurrentCalendar(ctx)
		if errors.Is(err, calendar.ErrNoCurrentYear) {
			return nil
		}
		if err == nil {
			out = y.Semesters
		}
		return err
	})
	return out
}

// offerings: one item per department and semester whose offerings wait on the caller (the Dean
// decides them together).
func (m InboxModules) offerings(ctx context.Context) ([]inbox.Item, error) {
	var out []inbox.Item
	for _, sem := range m.semesters(ctx) {
		os, err := m.Registration.ListOfferings(ctx, registration.OfferingFilter{SemesterID: sem.ID, Status: ptr(registration.OfferingSubmitted)})
		if err != nil {
			return nil, err
		}
		type dept struct {
			n     int
			from  *uuid.UUID
			since time.Time
		}
		depts := map[uuid.UUID]*dept{}
		var order []uuid.UUID
		for _, o := range os {
			d := depts[o.DepartmentID]
			if d == nil {
				if !m.Registration.CanApproveOfferings(ctx, o.DepartmentID) {
					continue
				}
				d = &dept{from: o.SubmittedBy, since: inbox.Since(o.SubmittedAt, o.UpdatedAt)}
				depts[o.DepartmentID] = d
				order = append(order, o.DepartmentID)
			}
			d.n++
		}
		units := m.unitNames(ctx, order)
		loc := i18n.LocaleFrom(ctx)
		semID := sem.ID
		for _, id := range order {
			d, unit := depts[id], id
			out = append(out, inbox.Item{Kind: inbox.KindOfferings, ID: id, Subject: units[id].Name(loc), Detail: strconv.Itoa(d.n),
				Reference: units[id].Code, Scope: &unit, From: d.from, Since: d.since, Semester: &semID,
				Href: "/admin/offerings?semester=" + sem.ID.String() + "&dept=" + id.String() + "&show=submitted"})
		}
	}
	return out, nil
}

// statusRequests: submitted ones wait on the Vice-Dean student records; approved ones on the
// registrar, to record. Each row is checked against the caller's rights on that student.
func (m InboxModules) statusRequests(status student.RequestStatus, kind inbox.Kind) func(context.Context) ([]inbox.Item, error) {
	return func(ctx context.Context) ([]inbox.Item, error) {
		rs, err := m.Students.Requests(ctx, nil, status, inboxLimit)
		if err != nil {
			return nil, err
		}
		var mine []student.StatusRequest
		rights := map[uuid.UUID]student.Rights{}
		for _, r := range rs {
			rt, ok := rights[r.StudentID]
			if !ok {
				rt = m.Students.RightsOn(ctx, r.StudentID)
				rights[r.StudentID] = rt
			}
			if (kind == inbox.KindStatusRequest && rt.Approve) || (kind == inbox.KindStatusRecord && rt.Record) {
				mine = append(mine, r)
			}
		}
		ids := make([]uuid.UUID, 0, len(mine))
		for _, r := range mine {
			ids = append(ids, r.StudentID)
		}
		names := m.holders(ctx, ids)
		out := make([]inbox.Item, 0, len(mine))
		for _, r := range mine {
			from, since := &r.RequestedBy, r.CreatedAt
			if kind == inbox.KindStatusRecord {
				from, since = r.DecidedBy, inbox.Since(r.DecidedAt, r.UpdatedAt)
			}
			out = append(out, inbox.Item{Kind: kind, ID: r.ID, Version: r.Version, Subject: names[r.StudentID].Name, Detail: string(r.Kind),
				Reference: names[r.StudentID].Matricule, From: from, Since: since,
				Href: "/admin/students/status-requests?status=" + string(status)})
		}
		return out, nil
	}
}

func (m InboxModules) corrections(ctx context.Context) ([]inbox.Item, error) {
	if !m.Students.CanDecideCorrections(ctx) {
		return nil, nil
	}
	cs, err := m.Students.Corrections(ctx, nil, student.CorrectionSubmitted, inboxLimit)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(cs))
	for _, c := range cs {
		ids = append(ids, c.StudentID)
	}
	names := m.holders(ctx, ids)
	out := make([]inbox.Item, 0, len(cs))
	for _, c := range cs {
		out = append(out, inbox.Item{Kind: inbox.KindRecordCorrection, ID: c.ID, Version: c.Version, Subject: names[c.StudentID].Name,
			Detail: c.Field + ": " + c.OldValue + " → " + c.NewValue, Reference: names[c.StudentID].Matricule, From: &c.RequestedBy,
			Since: c.CreatedAt, Href: "/admin/students/corrections"})
	}
	return out, nil
}

func (m InboxModules) documents(ctx context.Context) ([]inbox.Item, error) {
	qs, err := m.Students.ReviewQueue(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	loc := i18n.LocaleFrom(ctx)
	out := make([]inbox.Item, 0, len(qs))
	for _, q := range qs {
		doc := q.NameEN
		if loc == "fr" && q.NameFR != "" {
			doc = q.NameFR
		}
		out = append(out, inbox.Item{Kind: inbox.KindStudentDocument, ID: q.ID, Version: q.Version, Subject: q.Name, Detail: doc,
			Reference: q.Matricule, Since: q.UpdatedAt, Href: "/admin/students/documents"})
	}
	return out, nil
}

// exceptions: late registration (registrar) and over-credit (HOD) requests of this year's
// semesters, kept where the caller decides that kind for the student's department.
func (m InboxModules) exceptions(kind registration.ExceptionKind, ik inbox.Kind) func(context.Context) ([]inbox.Item, error) {
	return func(ctx context.Context) ([]inbox.Item, error) {
		var out []inbox.Item
		for _, sem := range m.semesters(ctx) {
			es, err := m.Registration.ListExceptions(ctx, registration.ExceptionFilter{SemesterID: sem.ID, Kind: &kind,
				Status: ptr(registration.ExceptionPending)})
			if err != nil {
				return nil, err
			}
			semID := sem.ID
			for _, e := range es {
				if !m.Registration.CanDecideException(ctx, kind, e.DepartmentID) {
					continue
				}
				dept := e.DepartmentID
				detail := ""
				if e.Credits != nil {
					detail = strconv.Itoa(*e.Credits)
				}
				out = append(out, inbox.Item{Kind: ik, ID: e.ID, Version: e.Version, Subject: e.Student.Name, Detail: detail,
					Reference: e.Student.Matricule, Scope: &dept, From: &e.RequestedBy, Since: e.RequestedAt, Semester: &semID,
					Href: "/admin/registration/exceptions?semester=" + sem.ID.String()})
			}
		}
		return out, nil
	}
}

// slips: pending ones wait on a cashier; confirmed ones on the Bursar (never the cashier who
// confirmed: From is them, so the Inbox leaves it out).
func (m InboxModules) slips(status payment.SlipStatus, kind inbox.Kind) func(context.Context) ([]inbox.Item, error) {
	return func(ctx context.Context) ([]inbox.Item, error) {
		if (kind == inbox.KindSlipCheck && !m.Payments.CanConfirm(ctx)) || (kind == inbox.KindSlipApproval && !m.Payments.CanApprove(ctx)) {
			return nil, nil
		}
		ss, err := m.Payments.ListSlips(ctx, &status)
		if err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, 0, len(ss))
		for _, s := range ss {
			ids = append(ids, s.StudentID)
		}
		holders, err := m.Payments.Holders(ctx, ids)
		if err != nil {
			return nil, err
		}
		tab := ""
		if kind == inbox.KindSlipApproval {
			tab = "?tab=approve"
		}
		out := make([]inbox.Item, 0, len(ss))
		for _, s := range ss {
			from, since := (*uuid.UUID)(nil), s.CreatedAt
			if kind == inbox.KindSlipApproval {
				from, since = s.ConfirmedBy, inbox.Since(s.ConfirmedAt, s.UpdatedAt)
			}
			out = append(out, inbox.Item{Kind: kind, ID: s.ID, Version: s.Version, Subject: holders[s.StudentID].Name,
				Detail: strconv.FormatInt(int64(s.Amount), 10) + " XAF · " + s.BankCode, Reference: s.Reference, From: from, Since: since,
				Href: "/admin/reconciliation" + tab})
		}
		return out, nil
	}
}

// InboxPeople adapts roles.Directory → inbox.People: who asked, by name.
func InboxPeople(tx ReadTx, d *roles.Directory) inbox.People { return inboxPeople{tx, d} }

type inboxPeople struct {
	tx ReadTx
	d  *roles.Directory
}

func (p inboxPeople) Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error) {
	var out map[uuid.UUID]string
	err := p.tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = p.d.Names(ctx, users)
		return err
	})
	return out, err
}

// marksSheets: sheets at the HOD or Dean step that the caller decides and didn't enter marks on (A-19).
func (m InboxModules) marksSheets(ctx context.Context) ([]inbox.Item, error) {
	if m.Marks == nil {
		return nil, nil
	}
	sheets, err := m.Marks.Waiting(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]inbox.Item, 0, len(sheets))
	for _, s := range sheets {
		dept, sem := s.DepartmentID, s.SemesterID
		since := inbox.Since(s.SubmittedAt, s.UpdatedAt)
		if s.Status == marks.StatusAtDean { // since the HOD passed it on (or it was routed)
			since = s.UpdatedAt
		}
		out = append(out, inbox.Item{Kind: inbox.KindMarksSheet, ID: s.ID, Version: s.Version, Subject: s.CourseCode + " · " + s.Group,
			Detail: string(marks.StageOf(s.Status)), Reference: s.CourseCode, Scope: &dept, Semester: &sem, From: s.SubmittedBy,
			Since: since, Href: "/admin/marks/" + s.ID.String()})
	}
	return out, nil
}

// deliberations: cohorts whose minutes the caller signs as jury president, or whose signed
// results they publish (A-20).
func (m InboxModules) deliberations(ctx context.Context) ([]inbox.Item, error) {
	if m.Results == nil {
		return nil, nil
	}
	ws, err := m.Results.Waiting(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]inbox.Item, 0, len(ws))
	for _, w := range ws {
		faculty, sem := w.FacultyID, w.SemesterID
		name := w.Programme.NameEN
		if i18n.LocaleFrom(ctx) == "fr" && w.Programme.NameFR != "" {
			name = w.Programme.NameFR
		}
		from := w.SignedBy
		if w.Step == results.StepSign {
			from = &w.ConvenedBy
		}
		out = append(out, inbox.Item{Kind: inbox.KindDeliberation, ID: w.ID, Version: w.Version,
			Subject: name + " · L" + strconv.Itoa(w.Level), Detail: string(w.Step), Reference: w.Programme.Code, Scope: &faculty,
			Semester: &sem, From: from, Since: w.Since, Href: "/admin/results/" + w.ID.String()})
	}
	return out, nil
}

// documentRequests: transcripts and attestations the Registrar can issue now (A-21).
func (m InboxModules) documentRequests(ctx context.Context) ([]inbox.Item, error) {
	if m.Transcripts == nil {
		return nil, nil
	}
	rs, err := m.Transcripts.Waiting(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]inbox.Item, 0, len(rs))
	for _, r := range rs { // the student asked: the Registrar only recorded it, so no From
		out = append(out, inbox.Item{Kind: inbox.KindDocumentRequest, ID: r.ID, Version: r.Version, Subject: r.Student.Name,
			Detail: documentDetail(r), Reference: r.Reference, Since: r.RequestedAt, Href: "/admin/transcripts/" + r.ID.String()})
	}
	return out, nil
}

// gradeAppeals: appeals the Registry sends on, the Dean decides, or the caller second-marks
// (A-21). A filed appeal is the student's: the Registry only recorded it, so no From.
func (m InboxModules) gradeAppeals(ctx context.Context) ([]inbox.Item, error) {
	if m.Results == nil {
		return nil, nil
	}
	as, err := m.Results.AppealsWaiting(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]inbox.Item, 0, len(as))
	for _, a := range as {
		faculty, sem := a.FacultyID, a.SemesterID
		subject := a.Student.Name + " · " + a.CourseCode
		if a.Student.Name == "" { // blind to the second marker
			subject = a.CourseCode
		}
		var from *uuid.UUID
		switch a.Status {
		case results.AppealAtDean:
			from = a.SentBy
		case results.AppealSecondMarking:
			from = a.AssignedBy
		}
		out = append(out, inbox.Item{Kind: inbox.KindGradeAppeal, ID: a.ID, Version: a.Version, Subject: subject, Detail: string(a.Status),
			Reference: a.Reference, Scope: &faculty, Semester: &sem, From: from, Since: a.Since(), Href: "/admin/appeals/" + a.ID.String()})
	}
	return out, nil
}

// resitSheets: courses' resit marks the caller approves as HOD (A-21).
func (m InboxModules) resitSheets(ctx context.Context) ([]inbox.Item, error) {
	if m.Results == nil {
		return nil, nil
	}
	ss, err := m.Results.ResitSheetsWaiting(ctx, inboxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]inbox.Item, 0, len(ss))
	for _, s := range ss {
		dept, sem := s.DepartmentID, s.SemesterID
		title := s.Course.TitleEN
		if i18n.LocaleFrom(ctx) == "fr" && s.Course.TitleFR != "" {
			title = s.Course.TitleFR
		}
		out = append(out, inbox.Item{Kind: inbox.KindResitSheet, ID: s.ID, Version: s.Version, Subject: title, Detail: string(s.Status),
			Reference: s.CourseCode, Scope: &dept, Semester: &sem, From: s.SubmittedBy, Since: timeOr(s.SubmittedAt, s.UpdatedAt),
			Href: "/admin/resits/sheets/" + s.ID.String()})
	}
	return out, nil
}

func timeOr(t *time.Time, or time.Time) time.Time {
	if t == nil {
		return or
	}
	return *t
}

// documentDetail is what an Inbox document item asks: issue a transcript or attestation, or
// reissue one whose grade changed (free, A-21).
func documentDetail(r transcript.Row) string {
	if r.ReissueDue {
		return "reissue"
	}
	return string(r.Kind)
}
