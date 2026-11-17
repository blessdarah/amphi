package lifecyclehttp

import "github.com/danielgtaylor/huma/v2"

// Each operation is tagged with its resource. The docs show these tags under one
// "Lifecycle" heading (x-tagGroups, built in internal/server/api.go).
const tagEligibility = "Eligibility"

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagEligibility, Description: "What is blocking a student from an action, and how to clear it (ADR-008)."},
	}
}
