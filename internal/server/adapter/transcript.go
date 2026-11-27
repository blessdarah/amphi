package adapter

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/rules"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// TranscriptStudents adapts student.Directory → transcript.Students.
func TranscriptStudents(d *student.Directory) transcript.Students { return transcriptStudents{d} }

type transcriptStudents struct{ d *student.Directory }

func toTranscriptStudent(p student.ProfileRow) transcript.Student {
	return transcript.Student{ID: p.ID, ProgrammeID: p.ProgrammeID, FacultyID: p.FacultyID, Name: p.Name, Matricule: p.Matricule,
		Level: p.Level, Status: string(p.Status)}
}

func (s transcriptStudents) Student(ctx context.Context, id uuid.UUID) (transcript.Student, error) {
	ps, err := s.d.Profiles(ctx, []uuid.UUID{id})
	if err != nil {
		return transcript.Student{}, err
	}
	if len(ps) == 0 {
		return transcript.Student{}, transcript.ErrUnknownStudent
	}
	return toTranscriptStudent(ps[0]), nil
}

func (s transcriptStudents) Students(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]transcript.Student, error) {
	ps, err := s.d.Profiles(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]transcript.Student, len(ps))
	for _, p := range ps {
		out[p.ID] = toTranscriptStudent(p)
	}
	return out, nil
}

func (s transcriptStudents) Find(ctx context.Context, query string, limit int) ([]transcript.Student, error) {
	if query == "" {
		return nil, nil
	}
	ls, err := s.d.Search(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]transcript.Student, 0, len(ls))
	for _, l := range ls {
		out = append(out, transcript.Student{ID: l.ID, ProgrammeID: l.ProgrammeID, FacultyID: l.FacultyID, Matricule: l.Matricule,
			Name: strings.TrimSpace(l.GivenNames + " " + l.FamilyName), Level: l.Level, Status: string(l.Status)})
	}
	return out, nil
}

// TranscriptResults adapts results.Directory → transcript.Results.
func TranscriptResults(d *results.Directory) transcript.Results { return transcriptResults{d} }

type transcriptResults struct{ d *results.Directory }

func (r transcriptResults) Published(ctx context.Context, id uuid.UUID) ([]transcript.PublishedSemester, error) {
	ps, err := r.d.Published(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]transcript.PublishedSemester, 0, len(ps))
	for _, p := range ps {
		sem := transcript.PublishedSemester{SemesterID: p.SemesterID, FacultyID: p.FacultyID, Level: p.Level, Attempted: p.Attempted,
			Earned: p.Earned, GPA: p.GPA, Outcome: string(p.Outcome)}
		for _, c := range p.Courses {
			sem.Courses = append(sem.Courses, transcript.PublishedCourse{OfferingID: c.OfferingID, Code: c.CourseCode, Credits: c.Credits,
				Total: c.Total, Letter: c.Letter, Point: c.Point, Outcome: c.Outcome})
		}
		out = append(out, sem)
	}
	return out, nil
}

// TranscriptHolds adapts hold.Directory → transcript.Holds: a hold in force that blocks
// transcripts (BR-FIN-002).
func TranscriptHolds(d *hold.Directory) transcript.Holds { return transcriptHolds{d} }

type transcriptHolds struct{ d *hold.Directory }

func (h transcriptHolds) Blocks(ctx context.Context, id uuid.UUID) (bool, error) {
	return h.d.Blocks(ctx, id, hold.BlockTranscripts)
}

// TranscriptCalendar adapts calendar.Directory → transcript.Calendar.
func TranscriptCalendar(d *calendar.Directory) transcript.Calendar { return transcriptCalendar{d} }

type transcriptCalendar struct{ d *calendar.Directory }

func (c transcriptCalendar) Semesters(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]transcript.SemesterName, error) {
	out := make(map[uuid.UUID]transcript.SemesterName, len(ids))
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		s, y, err := c.d.Semester(ctx, id)
		if errors.Is(err, calendar.ErrYearNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = transcript.SemesterName{NameEN: s.NameEN, NameFR: s.NameFR, Year: y.Code}
	}
	return out, nil
}

func (c transcriptCalendar) Year(ctx context.Context) int { return c.d.Today(ctx).Year() }

// TranscriptCatalogue adapts programme.Directory and registration.Directory → transcript.Catalogue.
func TranscriptCatalogue(p *programme.Directory, r *registration.Directory) transcript.Catalogue {
	return transcriptCatalogue{p, r}
}

type transcriptCatalogue struct {
	p *programme.Directory
	r *registration.Directory
}

func (c transcriptCatalogue) Programme(ctx context.Context, id uuid.UUID) (transcript.Programme, error) {
	p, err := c.p.Get(ctx, id)
	if err != nil {
		return transcript.Programme{}, err
	}
	return transcript.Programme{Code: p.Code, NameEN: p.NameEN, NameFR: p.NameFR}, nil
}

func (c transcriptCatalogue) CourseTitles(ctx context.Context, offerings []uuid.UUID) (map[uuid.UUID][2]string, error) {
	os, err := c.r.Offerings(ctx, offerings)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][2]string, len(os))
	for _, o := range os {
		out[o.ID] = [2]string{o.TitleEN, o.TitleFR}
	}
	return out, nil
}

// TranscriptRules adapts rules.Directory and calendar.Directory → transcript.Rules: how a
// cumulative GPA counts under the rules in force (A-08).
func TranscriptRules(r *rules.Directory, cal *calendar.Directory) transcript.Rules {
	return transcriptRules{r, cal}
}

type transcriptRules struct {
	r   *rules.Directory
	cal *calendar.Directory
}

func (t transcriptRules) Standing(ctx context.Context, faculty, semester uuid.UUID) (transcript.Standing, bool, error) {
	y, err := t.cal.YearOfSemester(ctx, semester)
	if errors.Is(err, calendar.ErrYearNotFound) {
		return transcript.Standing{}, false, nil
	}
	if err != nil {
		return transcript.Standing{}, false, err
	}
	in, ok, err := t.r.InForce(ctx, &faculty, y.StartsOn.Year())
	if err != nil || !ok || in.Standing == nil {
		return transcript.Standing{}, false, err
	}
	return transcript.Standing{Best: in.Standing.CGPA != rules.CGPALatestAttempt,
		Round: results.RoundTo(in.Standing.Decimals, in.Standing.Rounding == rules.RoundTruncate)}, true, nil
}
