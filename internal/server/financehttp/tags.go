package financehttp

import "github.com/danielgtaylor/huma/v2"

// Each operation is tagged with its resource. The docs show these tags under one
// "Finance" heading (x-tagGroups, built in internal/server/api.go).
const (
	tagFees           = "Fees"
	tagFeeStructures  = "Fee structures"
	tagPayments       = "Payments"
	tagBankSlips      = "Bank slips"
	tagReconciliation = "Reconciliation"
	tagWaivers        = "Waivers"
	tagScholarships   = "Scholarships"
	tagHolds          = "Holds"
)

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagFees, Description: "A student's invoice, instalments and holds (M17)."},
		{Name: tagFeeStructures, Description: "What each student owes for a year, by programme, level and category (M17, A-09)."},
		{Name: tagPayments, Description: "Paying by mobile money, payment history and receipts (M18, S-07, S-09)."},
		{Name: tagBankSlips, Description: "A student's bank slips (M18, S-08)."},
		{Name: tagReconciliation, Description: "Checking slips and bank statements (M18, A-10)."},
		{Name: tagWaivers, Description: "One-off waivers on an invoice: requested by bursary staff, decided by the Bursar (M17)."},
		{Name: tagScholarships, Description: "Scholarship schemes, nominations and awards (M17, P2-11)."},
		{Name: tagHolds, Description: "Holds: what blocks a student, placed by the system for overdue fees or by staff, and lifted with a reason (M17)."},
	}
}
