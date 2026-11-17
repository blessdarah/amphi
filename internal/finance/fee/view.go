package fee

import (
	"strconv"
	"strings"
	"time"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/money"
)

// FeesView is the S-06 read model (LLD M17 §4).
type FeesView struct {
	AcademicYear   string
	Summary        Summary
	NextInstalment *NextInstalment
	Instalments    []InstalmentView
	Lines          []LineView
	Waivers        []WaiverView
	Holds          []HoldView
	AsOf           time.Time
}

type Summary struct{ Total, Paid, Waived, Balance money.XAF }

type NextInstalment struct {
	Seq     int
	Amount  money.XAF // what is left to pay on it
	DueOn   time.Time
	Overdue bool
	Payable bool
}

type InstalmentView struct {
	Seq    int
	Amount money.XAF
	DueOn  time.Time
	Paid   money.XAF
	Status InstalmentStatus
}

type LineView struct {
	Item   string
	Label  string
	Amount money.XAF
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

// buildView assembles the read model. Pure: everything it needs is passed in.
func buildView(year AcademicYear, inv *Invoice, holds []ActiveHold, today, now time.Time, locale string) FeesView {
	v := FeesView{
		AcademicYear: year.Code,
		Summary:      Summary{Total: inv.Total(), Paid: inv.Paid(), Waived: inv.Waived(), Balance: inv.Balance()},
		Instalments:  []InstalmentView{},
		Lines:        []LineView{},
		Waivers:      []WaiverView{},
		Holds:        []HoldView{},
		AsOf:         now.UTC(),
	}
	for _, in := range inv.Instalments {
		v.Instalments = append(v.Instalments, InstalmentView{
			Seq: in.Seq, Amount: in.Amount, DueOn: in.DueOn, Paid: inv.InstalmentPaid(in.Seq),
			Status: inv.InstalmentStatusOn(in, today),
		})
	}
	if next, ok := inv.NextInstalment(); ok {
		v.NextInstalment = &NextInstalment{
			Seq: next.Seq, Amount: inv.InstalmentRemaining(next.Seq), DueOn: next.DueOn,
			Overdue: next.DueOn.Before(today),
			Payable: true, // TODO(M18): payment.initiate gate preview
		}
	}
	for _, l := range inv.Lines {
		v.Lines = append(v.Lines, LineView{Item: l.Item, Label: i18n.T(locale, "fee.item."+l.Item), Amount: l.Amount})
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
