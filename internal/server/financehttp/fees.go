// Package financehttp is the HTTP API for the finance context (fee, hold, payment).
// The structs here are the wire shapes: huma validates requests against them and
// generates the OpenAPI document from them. Handlers only translate between these
// types and service calls; no business rules live here.
package financehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/finance/fee"
	"unisys/internal/platform/apperr"
)

// ---------- wire types ----------

type FeesView struct {
	AcademicYear   string           `json:"academicYear" example:"2026/27"`
	Summary        FeesSummary      `json:"summary"`
	NextInstalment *NextInstalment  `json:"nextInstalment,omitempty" doc:"Absent when nothing is left to pay"`
	Instalments    []InstalmentView `json:"instalments"`
	Lines          []FeeLine        `json:"lines"`
	Waivers        []WaiverView     `json:"waivers"`
	Holds          []HoldView       `json:"holds"`
	AsOf           time.Time        `json:"asOf" doc:"Drives the offline \"Last updated\" label (ADR-010)"`
}

// Amounts are whole XAF francs: the franc has no minor unit.
type FeesSummary struct {
	Total    int64  `json:"total" doc:"Whole XAF francs"`
	Paid     int64  `json:"paid" doc:"Whole XAF francs"`
	Waived   int64  `json:"waived" doc:"Whole XAF francs"`
	Balance  int64  `json:"balance" doc:"Whole XAF francs, never below 0"`
	Currency string `json:"currency" enum:"XAF"`
}

type NextInstalment struct {
	Seq     int    `json:"seq"`
	Amount  int64  `json:"amount" doc:"What is left to pay on it, in whole XAF francs"`
	DueOn   string `json:"dueOn" format:"date" example:"2026-10-15"`
	Overdue bool   `json:"overdue"`
	Payable bool   `json:"payable"`
}

type InstalmentView struct {
	Seq    int    `json:"seq"`
	Amount int64  `json:"amount" doc:"Whole XAF francs"`
	DueOn  string `json:"dueOn" format:"date" example:"2026-10-15"`
	Paid   int64  `json:"paid" doc:"Whole XAF francs"`
	Status string `json:"status" enum:"paid,due,overdue"`
}

type FeeLine struct {
	Item   string `json:"item" example:"tuition"`
	Label  string `json:"label" doc:"Localised (EN/FR)"`
	Amount int64  `json:"amount" doc:"Whole XAF francs"`
}

type WaiverView struct {
	Sponsor string `json:"sponsor"`
	Amount  int64  `json:"amount" doc:"Whole XAF francs"`
}

type HoldView struct {
	Kind  string      `json:"kind" enum:"registration,documents,results"`
	Since time.Time   `json:"since"`
	Gate  apperr.Gate `json:"gate"`
}

type MyFeesOutput struct{ Body FeesView }

// ---------- operations ----------

// Register adds the finance operations to api.
func Register(api huma.API, fees *fee.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "getMyFees",
		Method:      http.MethodGet,
		Path:        "/v1/me/fees",
		Tags:        []string{tagFees},
		Metadata:    map[string]any{"module": "M17"}, // refused while Fees & billing is switched off
		Summary:     "My invoice, instalments and active holds for the current academic year (S-06)",
		Description: "`fee.no_invoice` (404) means there is no invoice for the year yet: show the empty state.\n" +
			"`student.not_found` (404) means the caller has no student record in this institution.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, _ *struct{}) (*MyFeesOutput, error) {
		v, err := fees.GetMyFees(ctx)
		if err != nil {
			return nil, err
		}
		return &MyFeesOutput{Body: toFeesView(v)}, nil
	})
}

// ---------- mapping ----------

const dateOnly = "2006-01-02"

func toFeesView(v fee.FeesView) FeesView {
	out := FeesView{
		AcademicYear: v.AcademicYear,
		Summary: FeesSummary{
			Total: int64(v.Summary.Total), Paid: int64(v.Summary.Paid), Waived: int64(v.Summary.Waived),
			Balance: int64(v.Summary.Balance), Currency: "XAF",
		},
		Instalments: make([]InstalmentView, 0, len(v.Instalments)),
		Lines:       make([]FeeLine, 0, len(v.Lines)),
		Waivers:     make([]WaiverView, 0, len(v.Waivers)),
		Holds:       make([]HoldView, 0, len(v.Holds)),
		AsOf:        v.AsOf,
	}
	if n := v.NextInstalment; n != nil {
		out.NextInstalment = &NextInstalment{Seq: n.Seq, Amount: int64(n.Amount),
			DueOn: n.DueOn.Format(dateOnly), Overdue: n.Overdue, Payable: n.Payable}
	}
	for _, in := range v.Instalments {
		out.Instalments = append(out.Instalments, InstalmentView{Seq: in.Seq, Amount: int64(in.Amount),
			DueOn: in.DueOn.Format(dateOnly), Paid: int64(in.Paid), Status: string(in.Status)})
	}
	for _, l := range v.Lines {
		out.Lines = append(out.Lines, FeeLine{Item: l.Item, Label: l.Label, Amount: int64(l.Amount)})
	}
	for _, w := range v.Waivers {
		out.Waivers = append(out.Waivers, WaiverView{Sponsor: w.Sponsor, Amount: int64(w.Amount)})
	}
	for _, h := range v.Holds {
		out.Holds = append(out.Holds, HoldView{Kind: h.Kind, Since: h.Since.UTC(), Gate: h.Gate})
	}
	return out
}
