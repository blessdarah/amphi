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
	}
}
