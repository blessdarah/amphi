package financehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/finance/fee"
)

// ---------- wire types: the bursary's view of invoices (M17 second slice) ----------

type FeeStudent struct {
	ID          string `json:"id" format:"uuid"`
	Matricule   string `json:"matricule"`
	Name        string `json:"name"`
	ProgrammeID string `json:"programmeId" format:"uuid"`
	FacultyID   string `json:"facultyId" format:"uuid"`
	Level       int    `json:"level"`
	Category    string `json:"category"`
}

type FeeAllocation struct {
	PaymentID string    `json:"paymentId" format:"uuid" doc:"The payment, or the credit ledger entry when source is credit"`
	Seq       int       `json:"seq"`
	Amount    int64     `json:"amount"`
	At        time.Time `json:"at"`
	Source    string    `json:"source" enum:"payment,credit"`
}

type FeeInvoice struct {
	ID          string           `json:"id" format:"uuid"`
	StructureID string           `json:"structureId" format:"uuid"`
	Status      string           `json:"status" enum:"issued,partially_paid,paid,waived"`
	IssuedAt    time.Time        `json:"issuedAt"`
	Version     int              `json:"version"`
	Summary     FeesSummary      `json:"summary"`
	Credited    int64            `json:"credited" doc:"Paid beyond what is owed after a later discount or waiver, moved to credit"`
	Lines       []FeeLine        `json:"lines"`
	Instalments []InstalmentView `json:"instalments"`
	Allocations []FeeAllocation  `json:"allocations"`
	Overdue     int64            `json:"overdue" doc:"Left on instalments past their due date and grace days"`
	Blocking    []int            `json:"blocking" doc:"Instalments putting the student on a fee hold"`
	Penalty     *FeePenalty      `json:"penalty" doc:"Snapshotted from the structure at issue"`
	Holds       FeeHoldSettings  `json:"holds" doc:"Snapshotted from the structure at issue"`
}

type FeeCreditEntry struct {
	ID        string    `json:"id" format:"uuid"`
	Amount    int64     `json:"amount" doc:"+ credit, − used"`
	Kind      string    `json:"kind" enum:"overpayment,invoice_excess,applied"`
	InvoiceID *string   `json:"invoiceId,omitempty" format:"uuid"`
	CreatedAt time.Time `json:"createdAt"`
}

type FeeInvoiceGap struct {
	ProgrammeID string    `json:"programmeId" format:"uuid"`
	Level       int       `json:"level"`
	Category    string    `json:"category"`
	Reason      string    `json:"reason" enum:"no_structure"`
	RecordedAt  time.Time `json:"recordedAt"`
}

type StudentFees struct {
	Student      FeeStudent         `json:"student"`
	AcademicYear string             `json:"academicYear"`
	Invoice      *FeeInvoice        `json:"invoice" doc:"null: no invoice for the year"`
	Missing      *FeeInvoiceGap     `json:"missing,omitempty" doc:"The enrolment found no published structure: issue it once one is published"`
	Credit       int64              `json:"credit"`
	CreditLedger []FeeCreditEntry   `json:"creditLedger"`
	Waivers      []FeeWaiver        `json:"waivers"`
	Awards       []ScholarshipAward `json:"awards"`
	Holds        []HoldView         `json:"holds"`
	AsOf         time.Time          `json:"asOf"`
}

type StudentFeesInput struct {
	StudentID      string `path:"studentId" format:"uuid"`
	AcademicYearID string `query:"academicYearId" format:"uuid" doc:"Default: the current year"`
}

type StudentFeesOutput struct{ Body StudentFees }

type FeeInvoiceRow struct {
	InvoiceID   string      `json:"invoiceId" format:"uuid"`
	Student     FeeStudent  `json:"student"`
	ProgrammeID string      `json:"programmeId" format:"uuid"`
	Level       int         `json:"level"`
	Category    string      `json:"category"`
	Status      string      `json:"status" enum:"issued,partially_paid,paid,waived"`
	Summary     FeesSummary `json:"summary"`
	Overdue     int64       `json:"overdue"`
	Blocking    []int       `json:"blocking"`
	Credit      int64       `json:"credit"`
	NextDue     *string     `json:"nextDue,omitempty" format:"date"`
	IssuedAt    time.Time   `json:"issuedAt"`
}

type FeeInvoiceCounts struct {
	All        int            `json:"all"`
	ByStatus   map[string]int `json:"byStatus"`
	Overdue    int            `json:"overdue"`
	WithCredit int            `json:"withCredit"`
	Missing    int            `json:"missing" doc:"Students without an invoice"`
	Billed     int64          `json:"billed"`
	Collected  int64          `json:"collected"`
	Balance    int64          `json:"balance"`
}

type ListInvoicesInput struct {
	AcademicYearID string `query:"academicYearId" format:"uuid" doc:"Default: the current year"`
	ProgrammeID    string `query:"programmeId" format:"uuid"`
	Level          int    `query:"level"`
	Status         string `query:"status" enum:"issued,partially_paid,paid,waived"`
	Overdue        string `query:"overdue" enum:"true,false"`
	HasCredit      string `query:"hasCredit" enum:"true,false"`
	Q              string `query:"q" maxLength:"100" doc:"Matricule prefix or part of the name"`
	Offset         int    `query:"offset" minimum:"0"`
	Limit          int    `query:"limit" minimum:"0" maximum:"500" doc:"Default 50"`
}

type ListInvoicesOutput struct {
	Body struct {
		AcademicYear string           `json:"academicYear"`
		Items        []FeeInvoiceRow  `json:"items"`
		Total        int              `json:"total" doc:"After the filters"`
		Counts       FeeInvoiceCounts `json:"counts" doc:"The whole year, before the filters"`
	}
}

type FeeYearInput struct {
	AcademicYearID string `query:"academicYearId" format:"uuid" doc:"Default: the current year"`
}

type FeeMissingInvoice struct {
	Student        FeeStudent    `json:"student"`
	Missing        FeeInvoiceGap `json:"missing"`
	StructureReady bool          `json:"structureReady" doc:"A structure is published for the student now: issuing will work"`
}

type ListMissingInvoicesOutput struct {
	Body struct {
		Items []FeeMissingInvoice `json:"items"`
	}
}

type IssueInvoiceInput struct {
	StudentID string `path:"studentId" format:"uuid"`
	Body      struct {
		AcademicYearID string `json:"academicYearId,omitempty" format:"uuid" doc:"Default: the current year"`
	}
}

type IssueInvoiceOutput struct {
	Body struct {
		InvoiceID string `json:"invoiceId" format:"uuid"`
	}
}

type IssueMissingInvoicesInput struct {
	Body struct {
		AcademicYearID string `json:"academicYearId,omitempty" format:"uuid" doc:"Default: the current year"`
	}
}

type IssueMissingInvoicesOutput struct {
	Body struct {
		Issued []string `json:"issued" doc:"Students who got their invoice"`
		Still  []string `json:"still" doc:"Students still without one: no structure yet"`
	}
}

// ---------- operations ----------

// RegisterInvoices adds the bursary's invoice operations (M17 second slice) to api.
func RegisterInvoices(api huma.API, svc *fee.Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tagFees},
			Metadata: map[string]any{"module": "M17"}, Summary: summary, Errors: structureErrors}
	}

	huma.Register(api, op("getStudentFees", http.MethodGet, "/v1/students/{studentId}/fees", "A student's fees for a year (Bursar, cashier)"),
		func(ctx context.Context, in *StudentFeesInput) (*StudentFeesOutput, error) {
			v, err := svc.GetStudentFees(ctx, uuid.MustParse(in.StudentID), optID(in.AcademicYearID))
			if err != nil {
				return nil, err
			}
			return &StudentFeesOutput{Body: toStudentFees(v)}, nil
		})

	list := op("listInvoices", http.MethodGet, "/v1/invoices", "A year's invoices, filtered, with counts (Bursar, cashier)")
	huma.Register(api, list, func(ctx context.Context, in *ListInvoicesInput) (*ListInvoicesOutput, error) {
		f := fee.InvoiceFilter{YearID: optID(in.AcademicYearID), ProgrammeID: optID(in.ProgrammeID), Overdue: optBool(in.Overdue),
			HasCredit: optBool(in.HasCredit), Q: in.Q, Offset: in.Offset, Limit: in.Limit}
		if in.Level != 0 {
			f.Level = &in.Level
		}
		if in.Status != "" {
			st := fee.InvoiceStatus(in.Status)
			f.Status = &st
		}
		l, err := svc.ListInvoices(ctx, f)
		if err != nil {
			return nil, err
		}
		out := &ListInvoicesOutput{}
		out.Body.AcademicYear, out.Body.Total = l.Year.Code, l.Total
		out.Body.Items = make([]FeeInvoiceRow, 0, len(l.Items))
		for _, r := range l.Items {
			row := FeeInvoiceRow{InvoiceID: r.InvoiceID.String(), Student: toStudentRef(r.Student), ProgrammeID: r.ProgrammeID.String(),
				Level: r.Level, Category: r.Category, Status: string(r.Status), Summary: toSummary(r.Summary), Overdue: int64(r.Overdue),
				Blocking: nonNilInts(r.Blocking), Credit: int64(r.Credit), IssuedAt: r.IssuedAt}
			if r.NextDue != nil {
				d := r.NextDue.Format(dateOnly)
				row.NextDue = &d
			}
			out.Body.Items = append(out.Body.Items, row)
		}
		c := l.Counts
		out.Body.Counts = FeeInvoiceCounts{All: c.All, ByStatus: map[string]int{}, Overdue: c.Overdue, WithCredit: c.WithCredit,
			Missing: c.Missing, Billed: int64(c.Billed), Collected: int64(c.Collected), Balance: int64(c.Balance)}
		for _, st := range fee.InvoiceStatuses {
			out.Body.Counts.ByStatus[string(st)] = c.ByStatus[st]
		}
		return out, nil
	})

	missing := op("listMissingInvoices", http.MethodGet, "/v1/invoices/missing", "Students without an invoice for a year (Bursar, cashier)")
	missing.Description = "Students whose enrolment found no published fee structure. `structureReady`: one is published now."
	huma.Register(api, missing, func(ctx context.Context, in *FeeYearInput) (*ListMissingInvoicesOutput, error) {
		ms, err := svc.ListMissingInvoices(ctx, optID(in.AcademicYearID))
		if err != nil {
			return nil, err
		}
		out := &ListMissingInvoicesOutput{}
		out.Body.Items = make([]FeeMissingInvoice, 0, len(ms))
		for _, m := range ms {
			out.Body.Items = append(out.Body.Items, FeeMissingInvoice{Student: toStudentRef(m.Student), Missing: toMissing(m.Gap),
				StructureReady: m.StructureReady})
		}
		return out, nil
	})

	issue := op("issueInvoice", http.MethodPost, "/v1/students/{studentId}/invoice", "Issue a student's invoice now (Bursar)")
	issue.Description = "From the structure published for the student's programme, level and category. An invoice already " +
		"issued is returned as it is. `fee.no_structure` (409): none is published yet."
	huma.Register(api, issue, func(ctx context.Context, in *IssueInvoiceInput) (*IssueInvoiceOutput, error) {
		id, err := svc.IssueInvoiceNow(ctx, uuid.MustParse(in.StudentID), optID(in.Body.AcademicYearID))
		if err != nil {
			return nil, err
		}
		out := &IssueInvoiceOutput{}
		out.Body.InvoiceID = id.String()
		return out, nil
	})

	all := op("issueMissingInvoices", http.MethodPost, "/v1/invoices/issue-missing", "Issue every missing invoice that now has a structure (Bursar)")
	huma.Register(api, all, func(ctx context.Context, in *IssueMissingInvoicesInput) (*IssueMissingInvoicesOutput, error) {
		r, err := svc.IssueMissingInvoices(ctx, optID(in.Body.AcademicYearID))
		if err != nil {
			return nil, err
		}
		out := &IssueMissingInvoicesOutput{}
		out.Body.Issued, out.Body.Still = idStrings(r.Issued), idStrings(r.Still)
		return out, nil
	})
}

// ---------- mapping ----------

func optID(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id := uuid.MustParse(s)
	return &id
}

func optBool(s string) *bool {
	if s == "" {
		return nil
	}
	b := s == "true"
	return &b
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

func nonNilInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

func toStudentRef(p fee.StudentProfile) FeeStudent {
	return FeeStudent{ID: p.ID.String(), Matricule: p.Matricule, Name: p.Name, ProgrammeID: p.ProgrammeID.String(),
		FacultyID: p.FacultyID.String(), Level: p.Level, Category: p.Category}
}

func toMissing(g fee.Gap) FeeInvoiceGap {
	return FeeInvoiceGap{ProgrammeID: g.ProgrammeID.String(), Level: g.Level, Category: g.Category, Reason: g.Reason, RecordedAt: g.RecordedAt}
}

func toStudentFees(v fee.StudentFeesView) StudentFees {
	out := StudentFees{Student: toStudentRef(v.Student), AcademicYear: v.AcademicYear.Code, Credit: int64(v.Credit),
		CreditLedger: make([]FeeCreditEntry, 0, len(v.CreditLedger)), Waivers: toWaivers(v.Waivers), Awards: toAwards(v.Awards),
		Holds: make([]HoldView, 0, len(v.Holds)), AsOf: v.AsOf}
	if d := v.Invoice; d != nil {
		inv := &FeeInvoice{ID: d.ID.String(), StructureID: d.StructureID.String(), Status: string(d.Status), IssuedAt: d.IssuedAt,
			Version: d.Version, Summary: toSummary(d.Summary), Credited: int64(d.Credited), Lines: toLines(d.Lines),
			Instalments: toInstalments(d.Instalments), Allocations: make([]FeeAllocation, 0, len(d.Allocations)),
			Overdue: int64(d.Overdue), Blocking: nonNilInts(d.Blocking)}
		inv.Penalty, inv.Holds = toRules(d.Rules)
		for _, a := range d.Allocations {
			inv.Allocations = append(inv.Allocations, FeeAllocation{PaymentID: a.PaymentID.String(), Seq: a.Seq, Amount: int64(a.Amount),
				At: a.At, Source: a.Source})
		}
		out.Invoice = inv
	}
	if v.Missing != nil {
		m := toMissing(*v.Missing)
		out.Missing = &m
	}
	for _, e := range v.CreditLedger {
		out.CreditLedger = append(out.CreditLedger, FeeCreditEntry{ID: e.ID.String(), Amount: int64(e.Amount), Kind: e.Kind,
			InvoiceID: idString(e.InvoiceID), CreatedAt: e.CreatedAt})
	}
	for _, h := range v.Holds {
		out.Holds = append(out.Holds, HoldView{Kind: h.Kind, Since: h.Since.UTC(), Gate: h.Gate})
	}
	return out
}
