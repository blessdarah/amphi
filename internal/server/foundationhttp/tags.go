package foundationhttp

import "github.com/danielgtaylor/huma/v2"

// Each operation is tagged with its resource. The docs show these tags under one
// "Foundation" heading (x-tagGroups, built in internal/server/api.go).
const (
	tagInstitution = "Institution"
	tagFaculties   = "Faculties"
	tagDepartments = "Departments"
	tagCourses     = "Courses"
	tagProgrammes  = "Programmes"
	tagCurricula   = "Curricula"
	tagRules       = "Academic rules"
	tagInbox       = "Inbox"
	tagRoles       = "Roles"
	tagPeople      = "People"
	tagStaff       = "Staff"
	tagCalendar    = "Academic calendar"
	tagCampuses    = "Campuses"
	tagModules     = "Modules"
	tagMe          = "Me"
	tagFiles       = "Files"
)

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagFiles, Description: "Private uploads: a signed slot, a confirmation, a short-lived link (ADR-011)."},
		{Name: tagInbox, Description: "Everything waiting on the caller's decision, gathered from every module (A-22). Decisions stay in each module."},
		{Name: tagMe, Description: "The signed-in user: account, roles held today, staff or student record, modules switched on. Sign-in itself is at the identity provider."},
		{Name: tagInstitution, Description: "The school itself: its profile, its set-up checks, and taking it live (M01 A)."},
		{Name: tagModules, Description: "The modules the institution bought, and switching them on or off (A-01, M30)."},
		{Name: tagCampuses, Description: "Campuses, and which campuses each faculty, school or department is on (M01 A, A-01)."},
		{Name: tagFaculties, Description: "Faculties and schools: proposals, the VC's decision, archiving and spreadsheet import (M01 B)."},
		{Name: tagDepartments, Description: "Departments under a faculty or school: create, rename, archive and spreadsheet import (M01 B)."},
		{Name: tagProgrammes, Description: "Programmes: what can be studied, owned by a department and approved by the Dean (M02)."},
		{Name: tagCurricula, Description: "Curriculum versions: the courses of a programme level by level, approved by the Vice-Dean, the Dean and senate (M02, A-07)."},
		{Name: tagRules, Description: "Academic rules: grade scale, CA / exam weights, pass and compensation, GPA and standing, resits; versioned by academic year, with faculty overrides, approved by the Vice-Chancellor (A-08)."},
		{Name: tagCalendar, Description: "Academic years, semesters, windows and closures; what is open today (M01 C, A-05)."},
		{Name: tagRoles, Description: "Role assignments: who holds which position, over which unit, from when to when (M04, A-02)."},
		{Name: tagStaff, Description: "Staff accounts: invite, edit, suspend, reactivate and deactivate (M04, A-04). Sign-in itself is at the identity provider."},
		{Name: tagPeople, Description: "People with an account, to choose whom to appoint (M04)."},
		{Name: tagCourses, Description: "The course bank: courses owned by departments, reused by any programme (M03)."},
	}
}
