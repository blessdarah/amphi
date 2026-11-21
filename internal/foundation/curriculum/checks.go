package curriculum

import (
	"slices"

	"github.com/google/uuid"
)

// Checks before submission (BR-FND-011, PRD Wave 0 §M02 "Validation before submission"):
//   - every semester of every level has credits, within the programme's semester limits;
//   - the credits across all levels equal the programme's total;
//   - every course is active in the course bank;
//   - every elective group can be satisfied with the courses listed in it.
//
// TODO(M03): "no prerequisite is scheduled after the course that needs it" once prerequisites
// exist (US-M03-03).
//
// Credits are counted per path. Before an option is chosen every student of a level follows
// the common path (""); from an option's level on, each option is its own path: its students
// take the common courses plus that option's. A semester counts its core courses plus the
// minimum credits of its elective groups.

// Problem is one failed check. Fields that don't apply are zero.
type Problem struct {
	Code       string    `json:"code"`
	Level      int       `json:"level,omitempty"`
	Semester   int       `json:"semester,omitempty"`
	Option     string    `json:"option,omitempty"`
	Credits    int       `json:"credits,omitempty"`
	Limit      int       `json:"limit,omitempty"` // the min, max or total it was checked against
	CourseID   uuid.UUID `json:"courseId,omitempty"`
	CourseCode string    `json:"courseCode,omitempty"`
	Group      string    `json:"group,omitempty"`
}

// Problem codes.
const (
	ProblemSemesterEmpty      = "semester_empty"
	ProblemSemesterBelowMin   = "semester_below_min"
	ProblemSemesterAboveMax   = "semester_above_max"
	ProblemTotalMismatch      = "total_mismatch"
	ProblemCourseNotActive    = "course_not_active"
	ProblemGroupEmpty         = "group_empty"
	ProblemGroupUnsatisfiable = "group_unsatisfiable"
)

// SemesterCredits is the builder's live counter for one semester of one path.
type SemesterCredits struct {
	Level    int    `json:"level"`
	Semester int    `json:"semester"`
	Option   string `json:"option,omitempty"`
	Credits  int    `json:"credits"`
}

// PathTotal is the credits across all levels for one path (an option, or "" without options).
type PathTotal struct {
	Option  string `json:"option,omitempty"`
	Credits int    `json:"credits"`
}

type Report struct {
	Problems  []Problem
	Semesters []SemesterCredits
	Totals    []PathTotal
}

// OK: nothing stops submission.
func (r Report) OK() bool { return len(r.Problems) == 0 }

// Check runs every check. courses are the courses of the version as the course bank has them
// now (a course missing from the map counts as not active).
func Check(p Programme, v Version, courses map[uuid.UUID]Course) Report {
	r := Report{Problems: []Problem{}, Semesters: []SemesterCredits{}, Totals: []PathTotal{}}

	// paths(level): the paths students of that level follow.
	paths := func(level int) []string {
		var out []string
		for _, o := range p.Options {
			if o.FromLevel <= level {
				out = append(out, o.Code)
			}
		}
		if len(out) == 0 {
			return []string{""}
		}
		slices.Sort(out)
		return out
	}
	on := func(option, path string) bool { return option == "" || option == path }
	credits := func(level, semester int, path string) int {
		n := 0
		for _, e := range v.Entries {
			if e.Kind == KindCore && e.Level == level && e.Semester == semester && on(e.Option, path) {
				n += e.Credits
			}
		}
		for _, g := range v.Groups {
			if g.Level == level && g.Semester == semester && on(g.Option, path) {
				n += g.MinCredits
			}
		}
		return n
	}

	final := paths(p.Levels) // every path a student can finish on
	totals := map[string]int{}
	for level := 1; level <= p.Levels; level++ {
		for semester := 1; semester <= SemestersPerLevel; semester++ {
			for _, path := range paths(level) {
				n := credits(level, semester, path)
				r.Semesters = append(r.Semesters, SemesterCredits{Level: level, Semester: semester, Option: path, Credits: n})
				at := Problem{Level: level, Semester: semester, Option: path, Credits: n}
				switch {
				case n == 0:
					at.Code = ProblemSemesterEmpty
					r.Problems = append(r.Problems, at)
				case p.MinSemesterCredits != nil && n < *p.MinSemesterCredits:
					at.Code, at.Limit = ProblemSemesterBelowMin, *p.MinSemesterCredits
					r.Problems = append(r.Problems, at)
				case p.MaxSemesterCredits != nil && n > *p.MaxSemesterCredits:
					at.Code, at.Limit = ProblemSemesterAboveMax, *p.MaxSemesterCredits
					r.Problems = append(r.Problems, at)
				}
				// A level before an option's start counts towards every final path.
				for _, f := range final {
					if path == f || (path == "" && f != "") {
						totals[f] += n
					}
				}
			}
		}
	}
	for _, f := range final {
		r.Totals = append(r.Totals, PathTotal{Option: f, Credits: totals[f]})
		if totals[f] != p.TotalCredits {
			r.Problems = append(r.Problems, Problem{Code: ProblemTotalMismatch, Option: f, Credits: totals[f], Limit: p.TotalCredits})
		}
	}

	for _, e := range v.Entries {
		if c, ok := courses[e.CourseID]; !ok || !c.Active {
			r.Problems = append(r.Problems, Problem{Code: ProblemCourseNotActive, CourseID: e.CourseID, CourseCode: e.CourseCode,
				Level: e.Level, Semester: e.Semester})
		}
	}
	for _, g := range v.Groups {
		n, found := 0, false
		for _, e := range v.Entries {
			if e.Kind == KindElective && e.Group == g.Code {
				n, found = n+e.Credits, true
			}
		}
		switch {
		case !found:
			r.Problems = append(r.Problems, Problem{Code: ProblemGroupEmpty, Group: g.Code, Level: g.Level, Semester: g.Semester})
		case n < g.MinCredits:
			r.Problems = append(r.Problems, Problem{Code: ProblemGroupUnsatisfiable, Group: g.Code, Level: g.Level,
				Semester: g.Semester, Credits: n, Limit: g.MinCredits})
		}
	}
	return r
}
