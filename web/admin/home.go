package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/me"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Home (Admin Flows A-22, Paper P6-22 "Home · Registrar / Dean FS / Lecturer"): one page for
// all staff, shaped by the person's main role. The greeting and where we are in the calendar,
// the role's unit at a glance (the university, a faculty, a department, or my teaching), what is
// waiting on them, and the deadlines of the next two weeks.
//
// Real data where a module provides it: the structure's counts (orgunit), head appointments to
// confirm (roles), faculties to approve (orgunit), vacant posts, the calendar's windows. Figures
// and lists whose module isn't built yet (Inbox A-22, results M15, fees M18, teaching M10, the
// audit log) show as "comes with …" instead of invented numbers.

// homeOrder ranks roles for choosing the one a Home is built around: the widest scope first,
// then the one with the most to decide.
var homeOrder = []string{"vice_chancellor", "registrar", "director_academic_affairs", "system_admin", "bursar",
	"director_hr", "dean", "vice_dean_programmes", "faculty_officer", "hod", "cashier"}

// mainRole is the role the Home is built around, or nil for staff with none (a lecturer).
func mainRole(m me.Me) *me.Role {
	var best *me.Role
	rank := func(key string) int {
		if i := slices.Index(homeOrder, key); i >= 0 {
			return i
		}
		return len(homeOrder)
	}
	for i := range m.Roles {
		r := &m.Roles[i]
		if r.Role == "student" {
			continue
		}
		if best == nil || rank(r.Role) < rank(best.Role) {
			best = r
		}
	}
	return best
}

type homePage struct {
	Today     string // "Thursday 19 November 2026 · First semester, week 12"
	Greeting  string
	Sub       string
	Glance    c.GlanceProps
	Tasks     []c.TaskRowProps
	TasksSub  string
	Deadlines []c.DateRowProps
	NoDates   string // why the deadlines list is empty
}

func (h *handlers) home(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.home.title")
	m, err := h.d.Me.Get(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if dash.OnlyApplicant(m) { // an applicant's portal is /apply (M05)
		redirect(w, r, "/apply")
		return
	}
	if m.Staff == nil && mainRole(m) == nil { // a student's role isn't a staff one
		if m.Student != nil { // a student's home is the student app's
			redirect(w, r, "/")
			return
		}
		v.Title = v.T("web.home.no_home_title")
		web.Render(w, r, http.StatusForbidden, v, lockedState(v, v.T("web.home.no_home_title"), v.T("web.home.no_home"), false))
		return
	}
	now := dash.Now(ctx, h.d.Clock)
	today := dash.Today(now)
	role := mainRole(m)
	st, _ := h.d.Units.Structure(ctx, false) // anyone signed in reads it; empty if it fails
	term := dash.CurrentTerm(ctx, h.d.Calendar, today)

	p := homePage{Greeting: strings.ReplaceAll(v.T(dash.GreetingKey(now)), "{name}", firstName(m.GivenNames))}
	p.Today = dash.LongDate(v, today)
	if term.Semester != nil {
		p.Today += " · " + strconvReplace(v.T("web.home.semester_week"), "{semester}", homeUnitName(v, term.Semester.NameEN, term.Semester.NameFR),
			"{n}", strconv.Itoa(term.Week))
	} else if term.Year != nil {
		p.Today += " · " + term.Year.Code
	}

	// the role's unit: the glance band and the calendar's faculty overrides follow it
	var unitID, faculty *uuid.UUID
	if role != nil && role.Unit != nil {
		unitID = &role.Unit.ID
		faculty = facultyOf(st, role.Unit.ID)
	}
	p.Glance = h.glance(v, role, st, unitID, term, now)

	var deadlines []dash.Event
	if term.Year != nil {
		deadlines = dash.Upcoming(*term.Year, today, faculty, 14)
	}
	who := []string{v.T("web.home.role.staff")}
	if role != nil {
		who = []string{v.T("role.name." + role.Role), scopeName(v, role)}
	}
	if len(deadlines) > 0 {
		when := dash.When(v, today, deadlines[0].On)
		if dash.DaysLeft(today, deadlines[0].On) <= 1 { // "closes today", but "closes Mon"
			when = strings.ToLower(when)
		}
		who = append(who, deadlines[0].Label(v)+" "+when)
	}
	p.Sub = join(" · ", who...)
	for _, e := range deadlines {
		p.Deadlines = append(p.Deadlines, c.DateRowProps{Month: strings.ToUpper(dash.Month(v, e.On, true)), Day: strconv.Itoa(e.On.Day()),
			Title: e.Label(v), Sub: dash.When(v, today, e.On), Urgent: e.Closes && dash.DaysLeft(today, e.On) <= 1})
	}
	switch {
	case term.Year == nil:
		p.NoDates = v.T("web.home.deadlines.no_calendar")
	case len(p.Deadlines) == 0:
		p.NoDates = v.T("web.home.deadlines.none")
	}

	p.Tasks = h.tasks(ctx, v, st, today)
	h.moneyWidgets(ctx, v, &p, now)
	p.TasksSub = v.T("web.home.waiting.none_sub")
	if n := len(p.Tasks); n > 0 {
		p.TasksSub = count(v.T(plural(n, "web.home.waiting.sub_one", "web.home.waiting.sub")), n)
	}
	web.Render(w, r, http.StatusOK, v, homeView(v, h.shell(r, v, "home", ""), p))
}

// glance is the band of four figures for the role's unit.
func (h *handlers) glance(v web.View, role *me.Role, st orgunit.Structure, unit *uuid.UUID, term dash.Term, now time.Time) c.GlanceProps {
	g := c.GlanceProps{Hide: v.T("web.home.glance.hide"), Show: v.T("web.home.glance.show")}
	if term.Year != nil {
		g.Meta = strconvReplace(v.T("web.home.glance.meta"), "{year}", term.Year.Code, "{time}", now.Format("15:04"))
	}
	soon := func(label, module string) c.Figure {
		return c.Figure{Label: v.T(label), Value: "—", Note: v.T("web.home.soon." + module), Soon: true}
	}
	fig := func(label string, n int, note string) c.Figure {
		return c.Figure{Label: v.T(label), Value: dash.Number(v, int64(n)), Note: note}
	}
	results := soon("web.home.glance.results", "results")
	fees := soon("web.home.glance.fees", "fees")
	pass := soon("web.home.glance.pass_rate", "results")
	switch {
	case role == nil: // staff with no role: their teaching
		g.Title = v.T("web.home.glance.teaching")
		g.Figures = []c.Figure{soon("web.home.glance.taught", "teaching"), soon("web.home.glance.marks", "marks"),
			soon("web.home.glance.attendance", "attendance"), soon("web.home.glance.my_pass_rate", "results")}
	case unit == nil: // the whole institution
		g.Title = v.T("web.home.glance.university")
		students, faculties, depts := 0, 0, 0
		for _, f := range st.Faculties {
			if f.Status != orgunit.StatusActive {
				continue
			}
			students += f.Students
			faculties++
			depts += f.ActiveDepartments()
		}
		g.Figures = []c.Figure{fig("web.home.glance.students", students,
			join(" · ", count(v.T(plural(faculties, "web.home.n_faculty", "web.home.n_faculties")), faculties),
				count(v.T(plural(depts, "web.home.n_department", "web.home.n_departments")), depts))), results, fees, pass}
	default:
		n, _, ok := findUnit(st, *unit)
		g.Title = strings.ReplaceAll(v.T("web.home.glance.unit"), "{unit}", homeUnitName(v, role.Unit.NameEN, role.Unit.NameFR))
		switch {
		case !ok:
			g.Figures = []c.Figure{soon("web.home.glance.students", "structure"), results, fees, pass}
		case n.Type == orgunit.TypeDepartment: // students are counted by faculty, so a department shows its catalogue
			g.Figures = []c.Figure{
				fig("web.home.glance.programmes", n.Programmes, count(v.T(plural(n.Courses, "web.home.n_course", "web.home.n_courses")), n.Courses)),
				results, soon("web.home.glance.marks", "marks"), pass}
		default:
			depts := n.ActiveDepartments()
			g.Figures = []c.Figure{fig("web.home.glance.students", n.Students,
				join(" · ", count(v.T(plural(depts, "web.home.n_department", "web.home.n_departments")), depts),
					count(v.T(plural(n.Programmes, "web.home.n_programme", "web.home.n_programmes")), n.Programmes))),
				results, fees, pass}
		}
	}
	return g
}

// tasks are the decisions waiting on the caller that exist today: head appointments to confirm,
// proposed faculties to approve, vacant posts to fill. The Inbox (A-22) gathers the rest later.
func (h *handlers) tasks(ctx context.Context, v web.View, st orgunit.Structure, today time.Time) []c.TaskRowProps {
	var out []c.TaskRowProps
	if list, err := h.d.Roles.Appointments(ctx, roles.AppointmentFilter{ToDecide: true}, 20); err == nil {
		for _, a := range list {
			n, fac, ok := findUnit(st, a.UnitID)
			if !ok {
				continue
			}
			days := dash.DaysLeft(dash.Today(a.CreatedAt), today)
			tone, due := c.Info, v.T("web.home.waiting.new")
			if days > 0 {
				tone, due = c.Warning, count(v.T(plural(days, "web.home.waiting.day", "web.home.waiting.days")), days)
			}
			out = append(out, c.TaskRowProps{Icon: c.IconAcademics, Tint: "lilac",
				Title: strconvReplace(v.T("web.home.task.confirm_head"), "{role}", v.T("role.name."+a.Role), "{unit}", homeUnitName(v, n.NameEN, n.NameFR)),
				Sub:   join(" · ", a.Name(), v.T("web.shell.academics")), Href: "/admin/structure/" + fac.String(), Due: due, DueTone: tone})
		}
	}
	if h.d.Units.CanApprove(ctx) {
		for _, f := range st.Faculties {
			if f.Status == orgunit.StatusProposed {
				out = append(out, c.TaskRowProps{Icon: c.IconFaculty, Tint: "blue",
					Title: strings.ReplaceAll(v.T("web.home.task.approve_faculty"), "{unit}", homeUnitName(v, f.NameEN, f.NameFR)),
					Sub:   v.T("web.home.task.proposed") + " · " + v.T("web.shell.academics"), Href: "/admin/structure/" + f.ID.String(),
					Due: v.T("web.home.waiting.new"), DueTone: c.Info})
			}
		}
	}
	if n := st.Vacant(); n > 0 && (h.d.Roles.CanAssign(ctx) || h.d.Roles.CanProposeHeads(ctx)) {
		out = append(out, c.TaskRowProps{Icon: c.IconStudents, Tint: "teal",
			Title: count(v.T(plural(n, "web.home.task.vacant_one", "web.home.task.vacant")), n),
			Sub:   v.T("web.home.task.vacant_sub"), Href: "/admin/structure", Due: v.T("web.home.waiting.open"), DueTone: c.Neutral})
	}
	return out
}

// findUnit finds a faculty or department in the structure, with the faculty it belongs to.
func findUnit(st orgunit.Structure, id uuid.UUID) (orgunit.Node, uuid.UUID, bool) {
	for _, f := range st.Faculties {
		if f.ID == id {
			return f, f.ID, true
		}
		for _, d := range f.Departments {
			if d.ID == id {
				return d, f.ID, true
			}
		}
	}
	return orgunit.Node{}, uuid.Nil, false
}

// facultyOf is the faculty a unit is in (itself for a faculty), for the calendar's overrides.
func facultyOf(st orgunit.Structure, id uuid.UUID) *uuid.UUID {
	if _, fac, ok := findUnit(st, id); ok {
		return &fac
	}
	return nil
}

func scopeName(v web.View, r *me.Role) string {
	if r.Unit == nil {
		return v.T("web.home.whole_university")
	}
	return homeUnitName(v, r.Unit.NameEN, r.Unit.NameFR)
}

func homeUnitName(v web.View, en, fr string) string {
	if v.Locale == "fr" && fr != "" {
		return fr
	}
	return en
}

func firstName(given string) string {
	if f := strings.Fields(given); len(f) > 0 {
		return f[0]
	}
	return given
}
