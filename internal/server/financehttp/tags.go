package financehttp

import "github.com/danielgtaylor/huma/v2"

// Each operation is tagged with its resource. The docs show these tags under one
// "Finance" heading (x-tagGroups, built in internal/server/api.go).
const tagFees = "Fees"

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagFees, Description: "A student's invoice, instalments and holds (M17)."},
	}
}
