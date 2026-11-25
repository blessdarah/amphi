package fee

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/money"
)

// FeesView is the S-06 read model (LLD M17 §4), with the second slice's discounts, penalties
// and credit.
type FeesView struct {
	AcademicYear   string
	Summary        Summary
	NextInstalment *NextInstalment
	Instalments    []InstalmentView
	Lines          []LineView
	Waivers        []WaiverView
	Holds          []HoldView
	Credit         money.XAF // the student's account credit, used by their next invoice
	AsOf           time.Time
}

// Summary: Total is every line (charges, discounts, penalties); Charges, Discounts (≤ 0) and
// Penalties break it down.
type Summary struct {
	Total, Paid, Waived, Balance  money.XAF
	Charges, Discounts, Penalties money.XAF
}

type NextInstalment struct {
	Seq     int
	Amount  money.XAF // what is left to pay on it
	DueOn   time.Time
	Overdue bool
	Payable bool
}

type InstalmentView struct {
	Seq       int
	Amount    money.XAF // its share plus its penalties
	DueOn     time.Time
	Paid      money.XAF
	Remaining money.XAF
	Status    InstalmentStatus
	Blocking  bool // BR-FIN-001: going overdue on it puts the student on a fee hold
}

type LineView struct {
	Item   string
	Label  string
	Amount money.XAF
	Kind   LineKind
	Seq    int // a penalty's instalment
}

type WaiverView struct {
	Sponsor string
	Amount  money.XAF
}

type HoldView struct {
	Kind  string
	Since time.Time
	Gate  apperr.Gate // same shape as eligibility (ADR-008), so clients reuse one component
}

func summaryOf(inv *Invoice) Summary {
	return Summary{Total: inv.Total(), Paid: inv.Paid().Sub(inv.Credited), Waived: inv.Waived(), Balance: inv.Balance(),
		Charges: inv.Charges(), Discounts: inv.Discounts(), Penalties: inv.Penalties()}
}

// lineLabel is a line's label in the caller's language.
func lineLabel(l Line, locale string) string {
	switch {
	case l.Label != "":
		return l.Label
	case l.Kind == LinePenalty:
		return strings.ReplaceAll(i18n.T(locale, "fee.line.penalty"), "{seq}", strconv.Itoa(l.Seq))
	}
	return i18n.T(locale, "fee.item."+l.Item)
}

func instalmentViews(inv *Invoice, today time.Time) []InstalmentView {
	rem := inv.remainings()
	out := make([]InstalmentView, 0, len(inv.Instalments))
	for _, in := range inv.Instalments {
		out = append(out, InstalmentView{Seq: in.Seq, Amount: inv.charge(in), DueOn: in.DueOn, Paid: inv.InstalmentPaid(in.Seq),
			Remaining: rem[in.Seq], Status: inv.InstalmentStatusOn(in, today), Blocking: in.BlocksRegistration})
	}
	return out
}

func lineViews(inv *Invoice, locale string) []LineView {
	out := make([]LineView, 0, len(inv.Lines))
	for _, l := range inv.Lines {
		out = append(out, LineView{Item: l.Item, Label: lineLabel(l, locale), Amount: l.Amount, Kind: l.Kind, Seq: l.Seq})
	}
	return out
}

// buildView assembles the read model. Pure: everything it needs is passed in.
func buildView(year AcademicYear, inv *Invoice, holds []ActiveHold, today, now time.Time, locale string) FeesView {
	v := FeesView{
		AcademicYear: year.Code,
		Summary:      summaryOf(inv),
		Instalments:  instalmentViews(inv, today),
		Lines:        lineViews(inv, locale),
		Waivers:      []WaiverView{},
		Holds:        []HoldView{},
		AsOf:         now.UTC(),
	}
	if next, ok := inv.NextInstalment(); ok {
		v.NextInstalment = &NextInstalment{
			Seq: next.Seq, Amount: inv.InstalmentRemaining(next.Seq), DueOn: next.DueOn,
			Overdue: next.DueOn.Before(today),
			Payable: true, // TODO(M18): payment.initiate gate preview
		}
	}
	for _, w := range inv.Waivers {
		v.Waivers = append(v.Waivers, WaiverView{Sponsor: w.Sponsor, Amount: w.Amount})
	}
	for _, h := range holds {
		v.Holds = append(v.Holds, HoldView{Kind: h.Kind, Since: h.Since, Gate: holdGate(inv, h)})
	}
	return v
}

// holdGate explains a hold and, for unpaid instalments of this invoice, how to clear it.
func holdGate(inv *Invoice, h ActiveHold) apperr.Gate {
	g := apperr.Gate{Code: "hold." + h.Kind, Reason: "hold." + h.Kind}
	if h.SourceType != "invoice_instalment" {
		return g
	}
	invID, seqStr, ok := strings.Cut(h.SourceRef, ":")
	seq, err := strconv.Atoi(seqStr)
	if !ok || err != nil || invID != inv.ID.String() {
		return g
	}
	g.Reason = "hold." + h.Kind + ".unpaid_instalment"
	g.Clear = &apperr.ClearAction{Type: "pay_instalment", Params: map[string]any{
		"seq": seq, "amount": int64(inv.InstalmentRemaining(seq)),
	}}
	return g
}

// ---------- the staff view of one student (bursary) ----------

// AllocationView is one part of a payment (or of credit) applied to an instalment.
type AllocationView struct {
	PaymentID uuid.UUID
	Seq       int
	Amount    money.XAF
	At        time.Time
	Source    string // payment, credit
}

// StudentFeesView is what the Bursar and cashiers see about one student's fees for a year.
type StudentFeesView struct {
	Student      StudentProfile
	AcademicYear AcademicYear
	Invoice      *InvoiceDetail // nil: no invoice for the year
	Missing      *Gap           // the enrolment found no structure (no invoice yet)
	Credit       money.XAF
	CreditLedger []CreditEntry
	Waivers      []WaiverItem // every waiver on the invoice, any status
	Awards       []AwardView  // the student's awards for the year, any status
	Holds        []HoldView
	AsOf         time.Time
}

// InvoiceDetail is an invoice with everything on it.
type InvoiceDetail struct {
	ID          uuid.UUID
	StructureID uuid.UUID
	Status      InvoiceStatus
	IssuedAt    time.Time
	Version     int
	Summary     Summary
	Credited    money.XAF
	Lines       []LineView
	Instalments []InstalmentView
	Allocations []AllocationView
	Overdue     money.XAF // left on instalments past their due date and grace days
	Blocking    []int     // instalments putting the student on a fee hold
	Rules       StructureRules
}

func invoiceDetail(inv *Invoice, today time.Time, locale string) *InvoiceDetail {
	d := &InvoiceDetail{ID: inv.ID, StructureID: inv.StructureID, Status: inv.Status, IssuedAt: inv.IssuedAt, Version: inv.Version,
		Summary: summaryOf(inv), Credited: inv.Credited, Lines: lineViews(inv, locale), Instalments: instalmentViews(inv, today),
		Allocations: make([]AllocationView, 0, len(inv.Allocations)), Overdue: inv.OverdueAmount(today),
		Blocking: inv.OverdueBlocking(today), Rules: inv.Rules}
	for _, a := range inv.Allocations {
		src := a.Source
		if src == "" {
			src = SourcePayment
		}
		d.Allocations = append(d.Allocations, AllocationView{PaymentID: a.PaymentID, Seq: a.Seq, Amount: a.Amount, At: a.At, Source: src})
	}
	return d
}
