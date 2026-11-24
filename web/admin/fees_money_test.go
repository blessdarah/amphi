package admin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	c "unisys/web/components"
)

// dump writes a rendered page for a look in a browser when FEES_DUMP names a folder.
func dump(t *testing.T, name, body string) {
	if dir := os.Getenv("FEES_DUMP"); dir != "" {
		page := `<!doctype html><html><head><meta charset="utf-8"><link rel="stylesheet" href="tokens.css"><link rel="stylesheet" href="components.css"><link rel="stylesheet" href="app.css"></head><body>` + body + `</body></html>`
		if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStudentFeesRenders(t *testing.T) {
	v := testView(t, "en")
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	stu, me := uuid.New(), uuid.New()
	inv := &fee.InvoiceDetail{ID: uuid.New(), Status: fee.InvoicePartiallyPaid, IssuedAt: now.AddDate(0, -1, 0),
		Summary: fee.Summary{Total: 260000, Charges: 350000, Discounts: -100000, Penalties: 10000, Paid: 40200, Waived: 50000, Balance: 169800},
		Lines: []fee.LineView{{Item: "registration", Label: "Registration", Amount: 50000, Kind: fee.LineCharge}, {Item: "tuition", Label: "Tuition", Amount: 300000, Kind: fee.LineCharge},
			{Label: "Vice-Chancellor's Merit Award", Amount: -100000, Kind: fee.LineDiscount}, {Item: "penalty:1", Label: "Late penalty · instalment 1", Amount: 10000, Kind: fee.LinePenalty, Seq: 1}},
		Instalments: []fee.InstalmentView{{Seq: 1, Amount: 160000, DueOn: now.AddDate(0, 0, -10), Paid: 40200, Remaining: 119800, Status: fee.InstalmentOverdue, Blocking: true},
			{Seq: 2, Amount: 100000, DueOn: now.AddDate(0, 3, 0), Remaining: 100000, Status: fee.InstalmentDue}},
		Allocations: []fee.AllocationView{{PaymentID: uuid.New(), Seq: 1, Amount: 40200, At: now, Source: fee.SourcePayment}},
		Overdue:     119800, Blocking: []int{1}}
	p := studentFeesPage{R: moneyRights{Read: true, Request: true, Approve: true}, Here: "/admin/fees/students/" + stu.String() + "?year=x",
		F: fee.StudentFeesView{Student: fee.StudentProfile{ID: stu, Matricule: "26SC0001", Name: "Mbah Precious Lum", Level: 300, Category: "regular"},
			AcademicYear: fee.AcademicYear{ID: uuid.New(), Code: "2026/27"}, Invoice: inv, Credit: 5000,
			CreditLedger: []fee.CreditEntry{{Amount: 5000, Kind: fee.CreditOverpayment, CreatedAt: now}},
			Waivers:      []fee.WaiverItem{{Waiver: fee.Waiver{Lines: []string{"tuition"}, Amount: 50000, Sponsor: "Mayor of Buea", Reason: "Council bursary", Status: fee.WaiverRequested, RequestedBy: me}}},
			Holds:        []fee.HoldView{{Kind: "fee", Since: now.AddDate(0, 0, -7)}}},
		Waiver: &waiverForm{Lines: map[string]bool{"tuition": true}, Mode: "amount", Errs: map[string]string{"sponsor": "Say who sponsors it"}}}
	body := render(t, studentFeesView(v, c.ShellProps{}, p))
	dump(t, "student", body)
	contains(t, body, "Mbah Precious Lum", "Fee lines · 2026/27", "Discount", "Penalty", "169,800 XAF", "Overdue", "Holding", "Fee hold",
		"/admin/students/holds?student="+stu.String(), "Request a waiver", `name="line" value="tuition" checked`, `name="line" value="penalty"`,
		"Say who sponsors it", "Mayor of Buea", "Paid more than owed", "You requested this waiver", "Fees")

	p.F.Invoice, p.Waiver, p.F.Missing = nil, nil, &fee.Gap{}
	p.R.Issue = true
	body = render(t, studentFeesView(v, c.ShellProps{}, p))
	contains(t, body, "Issue invoice now", "No invoice: no fee structure")
	if strings.Contains(body, "Request a waiver") {
		t.Error("no waiver without an invoice")
	}
}

func TestWaiversRenders(t *testing.T) {
	v := testView(t, "fr")
	me, other := uuid.New(), uuid.New()
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	mine := fee.WaiverItem{Waiver: fee.Waiver{ID: uuid.New(), InvoiceID: uuid.New(), Lines: []string{"tuition", "penalty"}, Amount: 50000, Sponsor: "Commune de Buea",
		Reason: "Bourse", Status: fee.WaiverRequested, RequestedBy: me, RequestedAt: now, Version: 1}, Student: fee.StudentProfile{Matricule: "26SC0001", Name: "Brenda Ngwa"}, Limit: 300000}
	theirs := mine
	theirs.ID, theirs.RequestedBy, theirs.CanDecide, theirs.Version = uuid.New(), other, true, 2
	p := waiversPage{R: moneyRights{Read: true, Request: true, Approve: true}, Tab: "requested", Rows: []fee.WaiverItem{mine, theirs}, Me: me,
		Names: map[uuid.UUID]string{other: "Comfort Bih"}, Tabs: []c.Tab{{Label: "Demandées", Count: "2", Active: true}},
		Bulk: &c.BulkProps{Form: "waivers-bulk", Action: "/admin/fees/waivers/bulk", Actions: []c.BulkAction{{Label: "Approuver", Value: "approve"}}}}
	body := render(t, waiversView(v, c.ShellProps{}, p))
	dump(t, "waivers", body)
	contains(t, body, "Exonérations", "Frais de scolarité", "Pénalités de retard", "Comfort Bih", "Vous", "Votre demande", "300 000 XAF",
		`/admin/fees/waivers/`+theirs.ID.String()+`/approve`, `value="`+theirs.ID.String()+`:2" form="waivers-bulk"`)
	if strings.Contains(body, `/admin/fees/waivers/`+mine.ID.String()+`/approve`) || strings.Contains(body, `value="`+mine.ID.String()+`:1"`) {
		t.Error("the requester can't decide their own waiver")
	}
}
