package lifecyclehttp

import "github.com/danielgtaylor/huma/v2"

// Each operation is tagged with its resource. The docs show these tags under one
// "Lifecycle" heading (x-tagGroups, built in internal/server/api.go).
const (
	tagEligibility   = "Eligibility"
	tagMatriculation = "Matriculation"
	tagStudents      = "Students"
	tagDocuments     = "Student documents"
	tagCorrections   = "Record corrections"
	tagStatus        = "Status changes"

	tagOfferings          = "Course offerings"
	tagRegistration       = "Course registration"
	tagRegistrationWindow = "Registration window"

	tagIntakes      = "Admission intakes"
	tagApplications = "Applications"
	tagLists        = "Admission lists"
	tagOffers       = "Offers"
	tagApplicants   = "Applicants"
)

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagEligibility, Description: "What is blocking a student from an action, and how to clear it (ADR-008)."},
		{Name: tagMatriculation, Description: "The ready list, preview, batch matriculation and migration from the old system (A-13)."},
		{Name: tagStudents, Description: "Student records and a student's own profile (A-14, S-01, S-02)."},
		{Name: tagDocuments, Description: "Required documents, submission and review (S-03)."},
		{Name: tagCorrections, Description: "Changing a locked identity field, with proof and the registrar's approval (S-04)."},
		{Name: tagStatus, Description: "Deferral, withdrawal, return, suspension, exclusion and transfer (S-05, A-14)."},
		{Name: tagOfferings, Description: "Which courses run in a semester, in which groups, for how many, taught by whom; HOD drafts, Dean approves (A-15)."},
		{Name: tagRegistration, Description: "A student's course registration, final on submit, and add/drop (S-10, S-11)."},
		{Name: tagRegistrationWindow, Description: "Following the window: progress, who hasn't registered, late and over-credit requests (A-17)."},
		{Name: tagIntakes, Description: "Admission campaigns: programmes, places, fees, dates and documents; open, close, archive (A-12)."},
		{Name: tagApplications, Description: "The review queue and vetting: form fee, documents, scores, flags and decisions (A-25)."},
		{Name: tagLists, Description: "Each faculty's admission list: the officer sends it, the Dean of the faculty approves or returns it."},
		{Name: tagOffers, Description: "Letters, offers, the waitlist and acceptance fees (A-27); paid offers go to the ready list (S-01)."},
		{Name: tagApplicants, Description: "Signing up, applying, uploading, submitting and answering the offer (applicant P0-P3)."},
	}
}
