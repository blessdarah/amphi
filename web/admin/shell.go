package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/web"
	c "unisys/web/components"
)

// The shell every staff page shares (Paper "08 Shell and breadcrumb"): the module rail, and
// the context panel of the module the page is in.

// shellFor is a Setup page's shell (A-01, A-02). active is the panel item's key.
func (h *handlers) shellFor(r *http.Request, v web.View, active string) c.ShellProps {
	return h.shell(r, v, "setup", active)
}

// academicsShell is an Academics page's shell (A-03 onwards).
func (h *handlers) academicsShell(r *http.Request, v web.View, active string) c.ShellProps {
	return h.shell(r, v, "academics", active)
}

// studentsHref is where the Students module opens for the caller, or "" (greyed, like Money)
// when none of its pages is theirs: the rail offers only the modules a role can use (Admin
// Flows, navigation map). A system administrator, for one, doesn't read student records.
func (h *handlers) studentsHref(ctx context.Context) string {
	switch {
	case h.d.Students != nil && h.d.Students.CanReadRecords(ctx):
		return "/admin/students"
	case h.d.Registration != nil && h.d.Registration.CanFollowWindow(ctx):
		return "/admin/registration"
	case h.readsAdmissions(ctx):
		return admissionsPath
	case h.d.Holds != nil && h.d.Holds.CanRead(ctx): // the Bursar and cashiers: Records → Holds
		return holdsPath
	}
	return ""
}

func (h *handlers) shell(r *http.Request, v web.View, mod, active string) c.ShellProps {
	ctx := r.Context()
	p := c.ShellProps{Brand: v.School}
	if len([]rune(p.Brand)) > 3 {
		p.Brand = string([]rune(p.Brand)[:3])
	}
	modulesOn := 0
	var switched []string // module codes the school has on
	if m, err := h.d.Me.Get(ctx); err == nil {
		switched = m.Modules
		p.Initials = initialsOf(m.GivenNames + " " + m.FamilyName)
		for _, code := range m.Modules {
			if md, ok := module.Lookup(code); ok && !md.Core {
				modulesOn++
			}
		}
	}
	p.Zones = []c.RailZone{
		{Label: v.T("web.shell.my_work"), Items: []c.RailItem{
			{Label: v.T("web.shell.home"), Icon: c.IconHome, Href: "/home", Active: mod == "home"}, {Label: v.T("web.shell.inbox"), Icon: c.IconInbox, Href: inboxRailHref(h), Badge: h.inboxBadge(ctx), Active: mod == "inbox"}}},
		{Label: v.T("web.shell.modules"), Items: []c.RailItem{
			{Label: v.T("web.shell.academics"), Icon: c.IconAcademics, Href: "/admin/structure", Active: mod == "academics"},
			{Label: v.T("web.shell.students"), Icon: c.IconStudents, Href: h.studentsHref(ctx), Active: mod == "students"},
			{Label: v.T("web.shell.money"), Icon: c.IconMoney, Href: h.moneyHref(ctx), Active: mod == "money"}, {Label: v.T("web.shell.halls"), Icon: c.IconHalls},
			{Label: v.T("web.shell.staff"), Icon: c.IconStaff}, {Label: v.T("web.shell.reports"), Icon: c.IconReports},
			{Label: v.T("web.admin.rail.comms"), Icon: c.IconBell, Href: "/admin/announcements", Active: mod == "comms"},
			{Label: v.T("web.fac.title"), Icon: c.IconBuilding, Href: h.facilitiesHref(ctx, slices.Contains(switched, "M26")), Active: mod == "facilities"},
			{Label: v.T("web.req.title"), Icon: c.IconHelp, Href: h.requestsHref(ctx, slices.Contains(switched, "M27")), Active: mod == "requests"}}},
		{Label: v.T("web.shell.admin_zone"), Items: []c.RailItem{
			{Label: v.T("web.shell.setup"), Icon: c.IconSetup, Href: "/admin/roles", Active: mod == "setup"}}},
	}
	item := func(key, label string, icon c.IconName, href, count string) c.NavItem {
		return c.NavItem{Label: label, Icon: icon, Href: href, Count: count, Active: key == active}
	}
	switch mod {
	case "home": // Home has the rail only (Paper P6-22)
	case "academics":
		p.Title, p.Tag = v.T("web.shell.academics"), ""
		faculties, programmes, courses := "", 0, 0
		if s, err := h.d.Units.Structure(ctx, false); err == nil {
			n := 0
			for _, f := range s.Faculties {
				if f.Status == orgunit.StatusActive {
					n++
				}
			}
			faculties = strconv.Itoa(n)
			for _, f := range s.Faculties {
				for _, d := range f.Departments {
					programmes += d.Programmes
					courses += d.Courses
				}
			}
		}
		p.Groups = []c.NavGroup{
			{Items: []c.NavItem{item("overview", v.T("web.shell.overview"), c.IconGrid, "", "")}},
			{Label: v.T("web.shell.structure"), Items: []c.NavItem{
				item("structure", v.T("web.shell.faculties_depts"), c.IconInstitution, "/admin/structure", faculties),
				item("programmes", v.T("web.shell.programmes"), c.IconAcademics, "/admin/programmes", panelCount(programmes)),
				item("courses", v.T("web.shell.course_bank"), c.IconBook, "/admin/courses", panelCount(courses)),
			}},
			{Label: v.T("web.shell.teaching"), Items: []c.NavItem{
				item("offerings", v.T("web.shell.offerings"), c.IconList, "/admin/offerings", ""),
				item("timetable", v.T("web.shell.timetable"), c.IconCalendar, "", ""),
				item("results", v.T("web.shell.results"), c.IconCheck, marksHref(h), ""),
			}},
			{Label: v.T("web.shell.academics_settings"), Items: []c.NavItem{
				item("rules", v.T("web.rules.title"), c.IconSetup, rulesHref(h), ""),
			}},
		}
		p.Footnote = v.T("web.shell.academics_note")
	case "money":
		h.moneyPanel(ctx, v, &p, active)
	case "students":
		p.Title, p.Tag, p.Footnote = v.T("web.shell.students"), "", v.T("web.admin.rail.students_note")
		p.Groups = h.studentsPanel(ctx, v, item)
	case "comms":
		p.Title, p.Tag, p.Footnote = v.T("web.admin.rail.comms"), "", v.T("web.admin.rail.comms_note")
		p.Groups = commsPanel(v, item)
	case "facilities":
		h.facilitiesPanel(r, v, &p, item)
	case "requests":
		h.requestsPanel(r, v, &p, item)
	case "inbox": // the Inbox page fills its own panel (inboxShell)
	default:
		p.Title, p.Tag, p.Footnote = v.T("web.shell.setup"), v.T("web.shell.admin"), v.T("web.shell.setup_note")
		campuses := ""
		active1 := campus.StatusActive
		if cs, err := h.d.Campuses.List(ctx, &active1); err == nil {
			campuses = strconv.Itoa(len(cs))
		}
		p.Groups = []c.NavGroup{
			{Label: v.T("web.shell.institution"), Items: []c.NavItem{
				item("profile", v.T("web.shell.profile"), c.IconInstitution, "/setup", ""),
				item("campuses", v.T("web.shell.campuses"), c.IconPin, "/setup", campuses),
				item("modules", v.T("web.shell.modules_page"), c.IconGrid, "/setup", count(v.T("web.shell.n_on"), modulesOn)),
			}},
			{Label: v.T("web.shell.people"), Items: []c.NavItem{
				item("staff", v.T("web.shell.staff_accounts"), c.IconStudents, "/admin/staff", ""),
				item("roles", v.T("web.shell.roles"), c.IconShield, "/admin/roles", strconv.Itoa(len(roles.Catalogue))),
				item("scopes", v.T("web.shell.scopes"), c.IconTree, "/admin/scopes", ""),
			}},
			{Label: v.T("web.shell.system"), Items: []c.NavItem{
				item("integrations", v.T("web.shell.integrations"), c.IconLink, "", ""),
				item("audit", v.T("web.shell.audit"), c.IconClock, "/admin/audit", ""),
				item("import", v.T("web.shell.import"), c.IconDownload, "/admin/structure/import", ""),
			}},
		}
	}
	p.SignOut = signOut(v)
	return p
}

// panelCount is a count for the panel, empty when there is nothing yet.
func panelCount(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}
