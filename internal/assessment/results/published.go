package results

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Published is one semester of a student's published results, as signed (transcripts, M16).
type Published struct {
	SemesterID, ProgrammeID, FacultyID uuid.UUID
	Level                              int
	PublishedAt                        time.Time
	Attempted, Earned                  int
	GPA                                *float64
	Outcome                            Outcome
	Courses                            []CourseResult
}

// PublishedLine is one student's line of a published deliberation.
type PublishedLine struct {
	DeliberationID, ProgrammeID, FacultyID, StudentID uuid.UUID
	Level                                             int
	Outcome                                           Outcome
	Courses                                           []CourseResult
}

// Directory is what other modules read about results. Plain methods, no exported interface:
// each consumer declares its own port. No access checks (the caller checked its own action) and
// no transaction of its own: call inside the caller's Tx.
type Directory struct{ store Store }

func NewDirectory(s Store) *Directory { return &Directory{store: s} }

// Published is a student's published results, oldest first. Offered to transcripts (M16).
func (d *Directory) Published(ctx context.Context, student uuid.UUID) ([]Published, error) {
	return d.store.PublishedFor(ctx, student)
}

// ---------- the resit list (A-21) ----------

// ResitCourse is one course of a semester's resit list: who resits it.
type ResitCourse struct {
	Course
	FacultyID   uuid.UUID
	Students    []ResitStudent
	Fee         int64      // per student, from the academic rules; 0: free
	Cap         string     // the highest grade a resit gives; "": no cap
	SheetID     *uuid.UUID // its resit sheet, once opened
	SheetStatus ResitStatus
}

// ResitStudent is one student who resits a course, with the grade they failed it with.
type ResitStudent struct {
	Student
	Letter string
	Total  *int // tenths
}

// Resits is a semester's resit list, from its published results (BR-ASSESS-005): each course a
// student failed, may resit under the rules, and whose semester the jury left at resit. Only the
// faculties whose results the caller reads. Courses by code.
func (s *Service) Resits(ctx context.Context, semester uuid.UUID) ([]ResitCourse, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []ResitCourse
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		reads := map[uuid.UUID]bool{}
		var err error
		out, err = s.resitList(ctx, semester, func(faculty uuid.UUID) bool {
			r, seen := reads[faculty]
			if !seen {
				r = s.reads(ctx, faculty)
				reads[faculty] = r
			}
			return r
		})
		return err
	})
	return out, err
}

// resitList is the resit list of the faculties keep says (inside a Tx), with each course's sheet.
func (s *Service) resitList(ctx context.Context, semester uuid.UUID, keep func(faculty uuid.UUID) bool) ([]ResitCourse, error) {
	lines, err := s.d.Store.PublishedIn(ctx, semester)
	if err != nil {
		return nil, err
	}
	byOffering := map[uuid.UUID]*ResitCourse{}
	var offerings, students []uuid.UUID
	for _, l := range lines {
		if l.Outcome != OutcomeResit || !keep(l.FacultyID) {
			continue
		}
		for _, c := range l.Courses {
			if c.Outcome != CourseFailed || !c.Resit {
				continue
			}
			rc, ok := byOffering[c.OfferingID]
			if !ok {
				rc = &ResitCourse{Course: Course{OfferingID: c.OfferingID, CourseCode: c.CourseCode, Credits: c.Credits}, FacultyID: l.FacultyID}
				byOffering[c.OfferingID] = rc
				offerings = append(offerings, c.OfferingID)
			}
			rc.Students = append(rc.Students, ResitStudent{Student: Student{ID: l.StudentID}, Letter: c.Letter, Total: c.Total})
			if !slices.Contains(students, l.StudentID) {
				students = append(students, l.StudentID)
			}
		}
	}
	if len(byOffering) == 0 {
		return nil, nil
	}
	courses, err := s.d.Registrations.Courses(ctx, offerings)
	if err != nil {
		return nil, err
	}
	rows, err := s.d.Students.Rows(ctx, students)
	if err != nil {
		return nil, err
	}
	sheets, err := s.d.Store.ResitSheetsIn(ctx, semester)
	if err != nil {
		return nil, err
	}
	names := map[uuid.UUID]Student{}
	for _, st := range rows {
		names[st.ID] = st
	}
	policies := map[uuid.UUID]*Policy{}
	out := make([]ResitCourse, 0, len(offerings))
	for _, id := range offerings {
		rc := byOffering[id]
		if c, ok := courses[id]; ok {
			rc.Course = c
		}
		p, seen := policies[rc.FacultyID]
		if !seen {
			pol, ok, err := s.d.Grading.Policy(ctx, rc.FacultyID, semester)
			if err != nil {
				return nil, err
			}
			if ok {
				p = &pol
			}
			policies[rc.FacultyID] = p
		}
		if p != nil {
			rc.Fee, rc.Cap = p.ResitFee, p.ResitCap
		}
		for _, sh := range sheets {
			if sh.OfferingID == id {
				sid := sh.ID
				rc.SheetID, rc.SheetStatus = &sid, sh.Status
			}
		}
		for i := range rc.Students {
			if st, ok := names[rc.Students[i].ID]; ok {
				rc.Students[i].Student = st
			}
		}
		slices.SortFunc(rc.Students, func(a, b ResitStudent) int { return strings.Compare(a.Matricule, b.Matricule) })
		out = append(out, *rc)
	}
	slices.SortFunc(out, func(a, b ResitCourse) int {
		if c := strings.Compare(a.CourseCode, b.CourseCode); c != 0 {
			return c
		}
		return strings.Compare(a.Group, b.Group)
	})
	return out, nil
}
