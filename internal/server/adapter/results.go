package adapter

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/rules"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// ResultsRegistrations adapts registration.Directory → results.Registrations.
func ResultsRegistrations(d *registration.Directory) results.Registrations {
	return resultsRegistrations{d}
}

type resultsRegistrations struct{ d *registration.Directory }

func (r resultsRegistrations) Cohorts(ctx context.Context, semester uuid.UUID) ([]results.Cohort, error) {
	cs, err := r.d.Cohorts(ctx, semester)
	if err != nil {
		return nil, err
	}
	out := make([]results.Cohort, 0, len(cs))
	for _, c := range cs {
		out = append(out, results.Cohort{ProgrammeID: c.ProgrammeID, FacultyID: c.FacultyID, Level: c.Level, Students: c.Students})
	}
	return out, nil
}

func (r resultsRegistrations) Lines(ctx context.Context, semester, programme uuid.UUID, level int) ([]results.Line, error) {
	ls, err := r.d.CohortLines(ctx, semester, programme, level)
	if err != nil {
		return nil, err
	}
	out := make([]results.Line, 0, len(ls))
	for _, l := range ls {
		out = append(out, results.Line{StudentID: l.StudentID, OfferingID: l.OfferingID, Credits: l.Credits})
	}
	return out, nil
}

func (r resultsRegistrations) Courses(ctx context.Context, offerings []uuid.UUID) (map[uuid.UUID]results.Course, error) {
	os, err := r.d.Offerings(ctx, offerings)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]results.Course, len(os))
	for _, o := range os {
		out[o.ID] = results.Course{OfferingID: o.ID, CourseID: o.CourseID, CourseCode: o.CourseCode, Group: o.Group,
			TitleEN: o.TitleEN, TitleFR: o.TitleFR, Credits: o.Credits}
	}
	return out, nil
}

// ResultsMarks adapts marks.Directory → results.Marks.
func ResultsMarks(d *marks.Directory) results.Marks { return resultsMarks{d} }

type resultsMarks struct{ d *marks.Directory }

func (m resultsMarks) Sheets(ctx context.Context, students map[uuid.UUID][]uuid.UUID) (map[uuid.UUID]results.Sheet, error) {
	ss, err := m.d.Sheets(ctx, students)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]results.Sheet, len(ss))
	for id, s := range ss {
		totals := make(map[uuid.UUID]int, len(s.Totals))
		for st, t := range s.Totals {
			totals[st] = int(t)
		}
		out[id] = results.Sheet{SheetID: s.SheetID, OfferingID: s.OfferingID, Status: string(s.Status), Approvers: s.Approvers,
			Totals: totals, Excused: s.Excused}
	}
	return out, nil
}

func (m resultsMarks) Statuses(ctx context.Context, semester uuid.UUID) (map[uuid.UUID]results.Sheet, error) {
	ss, err := m.d.Statuses(ctx, semester)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]results.Sheet, len(ss))
	for id, s := range ss {
		out[id] = results.Sheet{SheetID: s.SheetID, OfferingID: id, Status: string(s.Status)}
	}
	return out, nil
}

// ResultsStudents adapts student.Directory → results.Students.
func ResultsStudents(d *student.Directory) results.Students { return resultsStudents{d} }

type resultsStudents struct{ d *student.Directory }

func (s resultsStudents) Rows(ctx context.Context, ids []uuid.UUID) ([]results.Student, error) {
	rows, err := s.d.Rows(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]results.Student, 0, len(rows))
	for _, r := range rows {
		out = append(out, results.Student{ID: r.ID, Matricule: r.Matricule, Name: r.Name})
	}
	return out, nil
}

// ResultsGrading adapts rules.Directory and calendar.Directory → results.Grading: the academic
// rules in force for the faculty in the semester's year (A-08).
func ResultsGrading(r *rules.Directory, cal *calendar.Directory) results.Grading {
	return resultsGrading{r, cal}
}

type resultsGrading struct {
	r   *rules.Directory
	cal *calendar.Directory
}

func (g resultsGrading) Policy(ctx context.Context, faculty, semester uuid.UUID) (results.Policy, bool, error) {
	y, err := g.cal.YearOfSemester(ctx, semester)
	if errors.Is(err, calendar.ErrYearNotFound) {
		return results.Policy{}, false, nil
	}
	if err != nil {
		return results.Policy{}, false, err
	}
	in, ok, err := g.r.InForce(ctx, &faculty, y.StartsOn.Year())
	if err != nil || !ok || in.Scale == nil || in.Pass == nil || in.Standing == nil {
		return results.Policy{}, false, err
	}
	return results.Policy{
		Grade: func(tenths int) (results.Grade, bool) {
			res := in.Grade(float64(tenths) / 10)
			if res.Grade == nil {
				return results.Grade{}, false
			}
			return results.Grade{Letter: res.Grade.Letter, Point: res.Grade.Point, Rounded: res.Rounded, Outcome: string(res.Outcome),
				Resit: res.Resit}, true
		},
		PassMark:      in.Pass.PassMark,
		MinGPA:        in.Pass.MinGPA,
		MaxCourses:    in.Pass.MaxCourses,
		RoundGPA:      results.RoundTo(in.Standing.Decimals, in.Standing.Rounding == rules.RoundTruncate),
		ResitFee:      resitFee(in),
		ResitCap:      resitCap(in),
		ResitCapTotal: resitCapTotal(in),
		ResitMode:     resitMode(in),
	}, true, nil
}

// ResultsProgrammes adapts programme.Directory → results.Programmes.
func ResultsProgrammes(d *programme.Directory) results.Programmes { return resultsProgrammes{d} }

type resultsProgrammes struct{ d *programme.Directory }

func (p resultsProgrammes) Programme(ctx context.Context, id uuid.UUID) (results.Programme, error) {
	pr, err := p.d.Get(ctx, id)
	if err != nil {
		return results.Programme{}, err
	}
	return results.Programme{ID: pr.ID, Code: pr.Code, NameEN: pr.NameEN, NameFR: pr.NameFR}, nil
}

// ResultsStaff adapts staff.Directory and roles.Directory → results.Staff: a jury member is an
// active staff account.
func ResultsStaff(d *staff.Directory, r *roles.Directory) results.Staff { return resultsStaff{d, r} }

type resultsStaff struct {
	d *staff.Directory
	r *roles.Directory
}

func (s resultsStaff) Search(ctx context.Context, query string, limit int) ([]results.Person, error) {
	ms, err := s.d.Search(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]results.Person, 0, len(ms))
	for _, m := range ms {
		if m.Status == staff.StatusActive {
			out = append(out, results.Person{UserID: m.UserID, Name: strings.TrimSpace(m.GivenNames + " " + m.FamilyName), StaffNumber: m.StaffNumber})
		}
	}
	return out, nil
}

func (s resultsStaff) Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.r.Names(ctx, users)
}

func (s resultsStaff) Active(ctx context.Context, user uuid.UUID) (bool, error) {
	m, err := s.d.ForUser(ctx, user)
	if err != nil || m == nil {
		return false, err
	}
	return m.Status == staff.StatusActive, nil
}

func resitFee(r rules.Rules) int64 {
	if r.Resits == nil {
		return 0
	}
	return r.Resits.Fee
}

func resitCap(r rules.Rules) string {
	if r.Resits == nil {
		return ""
	}
	return r.Resits.Cap
}

func (m resultsMarks) Script(ctx context.Context, offering, student uuid.UUID) (results.Script, error) {
	sc, err := m.d.Script(ctx, offering, student)
	if err != nil {
		return results.Script{}, err
	}
	out := results.Script{SheetID: sc.SheetID, CA: int(sc.CA), ExamMax: int(sc.ExamMax), Entrants: sc.Entrants}
	if sc.Exam != nil {
		e := int(*sc.Exam)
		out.Exam = &e
	}
	return out, nil
}

// resitCapTotal is the cap grade's lowest mark in tenths (78 on a C-capped resit records 50).
func resitCapTotal(r rules.Rules) *int {
	if r.Resits == nil || r.Resits.Cap == "" || r.Scale == nil {
		return nil
	}
	for _, g := range r.Scale.Grades {
		if g.Letter == r.Resits.Cap {
			t := g.Min * 10
			return &t
		}
	}
	return nil
}

func resitMode(r rules.Rules) results.ResitMode {
	if r.Resits != nil && r.Resits.Mark == rules.ResitReplacesExam {
		return results.ResitReplacesExam
	}
	return results.ResitReplacesMark
}

func (r resultsRegistrations) Teaching(ctx context.Context, offering uuid.UUID) (results.Teaching, error) {
	o, err := r.d.Offering(ctx, offering)
	if err != nil {
		return results.Teaching{}, err
	}
	return results.Teaching{DepartmentID: o.DepartmentID, Lecturers: o.Lecturers}, nil
}
