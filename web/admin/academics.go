package admin

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/web"
	c "unisys/web/components"
)

// What the course bank and programme pages share (Academics → Programmes and Course bank,
// Paper P1-06 and P1-07): the departments with their faculty, the whole course bank and the
// curriculum versions, loaded once per page. A school has a few thousand courses at most, so
// the lists are paged in memory like the other records tables.

// dept is a department with its faculty, as the pages show them.
type dept struct {
	ID, FacultyID       uuid.UUID
	Code, Name, Faculty string
	Active              bool
}

// depts reads every department, by faculty then code.
func (h *handlers) depts(ctx context.Context, v web.View) ([]dept, map[uuid.UUID]dept) {
	s, err := h.d.Units.Structure(ctx, false)
	if err != nil {
		return nil, map[uuid.UUID]dept{}
	}
	var out []dept
	byID := map[uuid.UUID]dept{}
	for _, f := range s.Faculties {
		for _, d := range f.Departments {
			x := dept{ID: d.ID, FacultyID: f.ID, Code: d.Code, Name: d.Name(v.Locale), Faculty: f.Name(v.Locale),
				Active: d.Status == orgunit.StatusActive}
			out = append(out, x)
			byID[d.ID] = x
		}
	}
	return out, byID
}

// deptChoices are the active departments the caller may act on, for a drawer's select.
func deptChoices(ds []dept, may func(uuid.UUID) bool) []c.Option {
	var out []c.Option
	for _, d := range ds {
		if d.Active && may(d.ID) {
			out = append(out, c.Option{Value: d.ID.String(), Label: d.Name + " · " + d.Faculty})
		}
	}
	return out
}

// allCourses pages through the whole course bank (active and retired), ordered by code.
func (h *handlers) allCourses(ctx context.Context) ([]course.Course, error) {
	var out []course.Course
	var after *string
	for range 100 {
		page, err := h.d.Courses.List(ctx, course.Filter{After: after}, 500)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextAfter == nil {
			break
		}
		after = page.NextAfter
	}
	return out, nil
}

// allProgrammes pages through every programme, ordered by code.
func (h *handlers) allProgrammes(ctx context.Context, f programme.Filter) ([]programme.Programme, error) {
	var out []programme.Programme
	for range 100 {
		page, err := h.d.Programmes.List(ctx, f, 200)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextAfter == nil {
			break
		}
		f.After = page.NextAfter
	}
	return out, nil
}

// allVersions pages through curriculum versions (without their contents), newest first.
func (h *handlers) allVersions(ctx context.Context, f curriculum.Filter) ([]curriculum.View, error) {
	var out []curriculum.View
	for range 100 {
		page, err := h.d.Curricula.List(ctx, f, 200)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextAfter == nil {
			break
		}
		f.After = page.NextAfter
	}
	return out, nil
}

// ---------- labels ----------

func courseTitle(v web.View, x course.Course) string {
	if v.Locale == "fr" && x.TitleFR != "" {
		return x.TitleFR
	}
	return x.TitleEN
}

// otherTitle is the title in the other language, the muted line under it.
func otherTitle(v web.View, x course.Course) string {
	if v.Locale == "fr" {
		return x.TitleEN
	}
	return x.TitleFR
}

// spacedCode shows a course code the way people write it: CSC301 → CSC 301.
func spacedCode(code string) string {
	i := strings.IndexFunc(code, func(r rune) bool { return r >= '0' && r <= '9' })
	if i <= 0 {
		return code
	}
	return code[:i] + " " + code[i:]
}

func courseStatus(v web.View, s course.Status) (string, c.Tone) {
	if s == course.StatusActive {
		return v.T("web.courses.status.active"), c.Success
	}
	return v.T("web.courses.status." + string(s)), c.Neutral
}

func programmeStatus(v web.View, s programme.Status) (string, c.Tone) {
	tone := map[programme.Status]c.Tone{programme.StatusDraft: c.Neutral, programme.StatusActive: c.Success,
		programme.StatusClosed: c.Warning, programme.StatusRetired: c.Neutral}[s]
	return v.T("web.progs.status." + string(s)), tone
}

// curriculumStatus is a curriculum version's state as a word and a tone: where it is in the chain,
// or for an approved one what it means today.
func curriculumStatus(v web.View, x curriculum.View) (string, c.Tone) {
	if x.Status == curriculum.StatusApproved {
		switch x.Phase {
		case curriculum.PhaseActive:
			return v.T("web.curr.phase.active"), c.Success
		case curriculum.PhaseSuperseded:
			return v.T("web.curr.phase.superseded"), c.Neutral
		}
		return v.T("web.curr.phase.approved"), c.Info
	}
	tone := map[curriculum.Status]c.Tone{curriculum.StatusDraft: c.Neutral, curriculum.StatusReturned: c.Warning,
		curriculum.StatusAtViceDean: c.Info, curriculum.StatusAtDean: c.Info, curriculum.StatusAtSenate: c.Info}[x.Status]
	return v.T("web.curr.status." + string(x.Status)), tone
}

// versionLabel names a version: "v3 · 2027/28".
func versionLabel(x curriculum.Version) string {
	return "v" + strconv.Itoa(x.Number) + " · " + yearLabel(x.FromYear)
}

// levelNumber is how the school names a level: 1 → 100, 3 → 300 (LMD levels are hundreds).
func levelNumber(level int) int { return level * 100 }

// progLevelLabel is "Level 200".
func progLevelLabel(v web.View, level int) string {
	return strings.ReplaceAll(v.T("web.curr.level"), "{n}", strconv.Itoa(levelNumber(level)))
}

// creditText is "30 cr".
func creditText(v web.View, n int) string {
	return strings.ReplaceAll(v.T("web.curr.cr"), "{n}", strconv.Itoa(n))
}

// sortedKeys is a map's keys, sorted.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
