package admin

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// What the Students, offerings and Communications pages share (A-13 to A-17, M28): their
// shells, and the semester a semester page is about.

// studentsShell is a Students page's shell (Paper P3-00, P4-17). active is the panel item's key.
func (h *handlers) studentsShell(r *http.Request, v web.View, active string) c.ShellProps {
	return h.shell(r, v, "students", active)
}

// commsShell is a Communications page's shell (announcements, M28).
func (h *handlers) commsShell(r *http.Request, v web.View, active string) c.ShellProps {
	return h.shell(r, v, "comms", active)
}

// studentsPanel is the Students module's context panel (Paper P3-00): intake, records, semester.
// Pages not built yet show greyed out.
// The INTAKE group's admissions entries (Admissions, Review queue, lists, letters, offers) show only
// to those with the right (h.admissionsItems); the students' document review moves to Records.
func (h *handlers) studentsPanel(ctx context.Context, v web.View, item func(key, label string, icon c.IconName, href, count string) c.NavItem) []c.NavGroup {
	intake := h.admissionsItems(ctx, v, item)
	intake = append(intake, item("matriculation", v.T("web.admin.rail.students_matriculation"), c.IconIDCard, "/admin/matriculation", ""))
	holdsHref, holdsCount := h.holdsNav(ctx)
	return []c.NavGroup{
		{Items: []c.NavItem{item("overview", v.T("web.shell.overview"), c.IconGrid, "", "")}},
		{Label: v.T("web.admin.rail.students_intake"), Items: intake},
		{Label: v.T("web.admin.rail.students_records"), Items: []c.NavItem{
			item("students", v.T("web.admin.rail.students_all"), c.IconStudents, "/admin/students", ""),
			item("documents", v.T("web.admissions.nav.student_documents"), c.IconList, "/admin/students/documents", ""),
			item("status", v.T("web.admin.rail.students_status"), c.IconUpDown, "/admin/students/status-requests", ""),
			item("corrections", v.T("web.admin.rail.students_corrections"), c.IconCheck, "/admin/students/corrections", ""),
			item("holds", v.T("web.admin.rail.students_holds"), c.IconLock, holdsHref, holdsCount),
		}},
		{Label: v.T("web.admin.rail.students_semester"), Items: []c.NavItem{
			item("registration", v.T("web.admin.rail.students_registration"), c.IconCalendar, "/admin/registration", ""),
		}},
	}
}

// commsPanel is the Communications module's context panel.
func commsPanel(v web.View, item func(key, label string, icon c.IconName, href, count string) c.NavItem) []c.NavGroup {
	return []c.NavGroup{
		{Label: v.T("web.admin.rail.comms_announcements"), Items: []c.NavItem{
			item("sent", v.T("web.admin.rail.comms_sent"), c.IconList, "/admin/announcements", ""),
			item("new", v.T("web.admin.rail.comms_new"), c.IconPlus, "/admin/announcements/new", ""),
		}},
	}
}

// semesterPick is the current academic year's semesters and the one a page shows.
type semesterPick struct {
	Year string
	List []calendar.Semester
	Sel  *calendar.Semester
}

// ID is the chosen semester's id, or "".
func (p semesterPick) ID() string {
	if p.Sel == nil {
		return ""
	}
	return p.Sel.ID.String()
}

// Name is the chosen semester's name in the page's language, with its year.
func (p semesterPick) Name(locale string) string {
	if p.Sel == nil {
		return ""
	}
	n := p.Sel.NameEN
	if locale == "fr" {
		n = p.Sel.NameFR
	}
	return p.Year + " · " + n
}

// semesters finds the year that contains today (or the latest published one) and picks the
// semester asked for, else today's, else the next to start, else the last. Registration reads the
// current year's semesters only.
func (h *handlers) semesters(ctx context.Context, want string) semesterPick {
	var p semesterPick
	today := dash.Today(dash.Now(ctx, h.d.Clock))
	years, err := h.d.Calendar.ListYears(ctx, nil)
	if err != nil {
		return p
	}
	t := dash.TermOn(years, today)
	if t.Year == nil {
		for i := range years {
			if years[i].Status != calendar.YearDraft {
				t.Year = &years[i]
				break
			}
		}
	}
	if t.Year == nil {
		return p
	}
	y, err := h.d.Calendar.GetYear(ctx, t.Year.ID)
	if err != nil {
		return p
	}
	p.Year, p.List = y.Code, y.Semesters
	if len(p.List) == 0 {
		return p
	}
	if id, err := uuid.Parse(want); err == nil {
		for i := range p.List {
			if p.List[i].ID == id {
				p.Sel = &p.List[i]
				return p
			}
		}
	}
	for i := range p.List {
		s := &p.List[i]
		if !today.Before(s.StartsOn) && !today.After(s.EndsOn) {
			p.Sel = s
			return p
		}
	}
	for i := range p.List {
		if today.Before(p.List[i].StartsOn) {
			p.Sel = &p.List[i]
			return p
		}
	}
	p.Sel = &p.List[len(p.List)-1]
	return p
}

// semesterOptions are the year's semesters for the picker.
func semesterOptions(v web.View, p semesterPick) []c.Option {
	out := make([]c.Option, 0, len(p.List))
	for _, s := range p.List {
		n := s.NameEN
		if v.Locale == "fr" {
			n = s.NameFR
		}
		out = append(out, c.Option{Value: s.ID.String(), Label: p.Year + " · " + n})
	}
	return out
}

// withQuery is path with these query values (empty ones left out).
func withQuery(path string, pairs ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}
