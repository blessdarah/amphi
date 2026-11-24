package financehttp

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

// ---------- wire types ----------

type StructureItem struct {
	Code   string `json:"code" enum:"registration,tuition,faculty_dues,lab,insurance,id_card,medical,sports,library"`
	Amount int64  `json:"amount" minimum:"0" doc:"Whole XAF francs"`
}

type StructureInstalment struct {
	Seq                int     `json:"seq,omitempty" readOnly:"true" doc:"Set from the order given"`
	Percent            float64 `json:"percent" exclusiveMinimum:"0" maximum:"100" example:"40.5" doc:"At most two decimals"`
	DueOn              string  `json:"dueOn" format:"date" example:"2027-10-15"`
	BlocksRegistration bool    `json:"blocksRegistration" doc:"BR-FIN-001: missing this deadline places a registration hold"`
}

// FeePenalty is a structure's late-payment penalty (P2-09).
type FeePenalty struct {
	Amount    int64  `json:"amount" minimum:"1" doc:"Whole XAF francs (flat), or basis points of the late instalment (percent: 500 = 5 %)"`
	Type      string `json:"type" enum:"flat,percent"`
	AfterDays int    `json:"afterDays" minimum:"0" maximum:"365" doc:"Added once the instalment is this many days late and still unpaid"`
	Mode      string `json:"mode" enum:"per_instalment,once"`
	Cap       int64  `json:"cap,omitempty" minimum:"0" doc:"Most a student pays in penalties on one invoice; 0: no cap"`
}

// FeeHoldSettings are a structure's fee-hold settings (P2-09 Fee holds).
type FeeHoldSettings struct {
	GraceDays   int      `json:"graceDays" minimum:"0" maximum:"365" doc:"Days after a due date before the hold starts"`
	IgnoreBelow int64    `json:"ignoreBelow" minimum:"0" doc:"Overdue amounts below this (XAF) don't put anyone on hold"`
	Blocks      []string `json:"blocks" minItems:"1" uniqueItems:"true" enum:"registration,results,transcripts,exams,hall" doc:"What a student on a fee hold can't do"`
	LiftRoles   []string `json:"liftRoles" maxItems:"12" doc:"Roles that may lift a fee hold by hand (role keys); the Bursar always can"`
	Reasons     []string `json:"reasons" maxItems:"10" doc:"Reasons offered when lifting by hand"`
}

type FeeStructure struct {
	ID             string                `json:"id" format:"uuid"`
	AcademicYearID string                `json:"academicYearId" format:"uuid"`
	AcademicYear   string                `json:"academicYear" example:"2027/28"`
	ProgrammeID    string                `json:"programmeId" format:"uuid"`
	ProgrammeCode  string                `json:"programmeCode" example:"BSC-CSC"`
	Level          int                   `json:"level" example:"200"`
	Category       string                `json:"category" example:"regular"`
	Number         int                   `json:"number" doc:"v1, v2 … for this year, programme, level and category"`
	Status         string                `json:"status" enum:"draft,published,superseded"`
	Phase          string                `json:"phase" enum:"draft,approved,active,closed,superseded" doc:"approved: published, its year hasn't started. closed: its year has ended"`
	Total          int64                 `json:"total" doc:"Whole XAF francs"`
	Items          []StructureItem       `json:"items"`
	Instalments    []StructureInstalment `json:"instalments"`
	Penalty        *FeePenalty           `json:"penalty" doc:"null: no late penalty"`
	Holds          FeeHoldSettings       `json:"holds"`
	Version        int                   `json:"version" doc:"Send it back on every change (optimistic lock)"`
	CreatedAt      time.Time             `json:"createdAt"`
	UpdatedAt      time.Time             `json:"updatedAt"`
	PublishedAt    *time.Time            `json:"publishedAt,omitempty"`
	PublishedBy    *string               `json:"publishedBy,omitempty" format:"uuid"`
}

type FeeStructureOutput struct{ Body FeeStructure }

type CreateFeeStructureOutput struct {
	Location string `header:"Location"`
	Body     FeeStructure
}

type CreateFeeStructureInput struct {
	Body struct {
		AcademicYearID string                `json:"academicYearId" format:"uuid"`
		ProgrammeID    string                `json:"programmeId" format:"uuid"`
		Level          int                   `json:"level" minimum:"100" maximum:"900" multipleOf:"100" example:"200"`
		Category       string                `json:"category" minLength:"2" maxLength:"40" pattern:"^[a-z][a-z0-9_]+$" example:"regular"`
		Items          []StructureItem       `json:"items,omitempty" maxItems:"9"`
		Instalments    []StructureInstalment `json:"instalments,omitempty" maxItems:"12"`
		Penalty        *FeePenalty           `json:"penalty,omitempty"`
		Holds          *FeeHoldSettings      `json:"holds,omitempty" doc:"Default: no grace, block registration, only the Bursar lifts"`
	}
}

type UpdateFeeStructureRulesInput struct {
	StructureID string `path:"structureId" format:"uuid"`
	Body        struct {
		Version int             `json:"version" minimum:"1"`
		Penalty *FeePenalty     `json:"penalty,omitempty" doc:"Absent or null: no late penalty"`
		Holds   FeeHoldSettings `json:"holds"`
	}
}

type ListFeeStructuresInput struct {
	AcademicYearID string `query:"academicYearId" format:"uuid"`
	ProgrammeID    string `query:"programmeId" format:"uuid"`
	Level          int    `query:"level" doc:"Default: every level"`
	Category       string `query:"category"`
	Status         string `query:"status" enum:"draft,published,superseded" doc:"Default: all"`
}

type ListFeeStructuresOutput struct {
	Body struct {
		Items []FeeStructure `json:"items"`
	}
}

type FeeStructureIDInput struct {
	StructureID string `path:"structureId" format:"uuid"`
}

type UpdateFeeStructureInput struct {
	StructureID string `path:"structureId" format:"uuid"`
	Body        struct {
		Version     int                   `json:"version" minimum:"1"`
		Items       []StructureItem       `json:"items" maxItems:"9" doc:"The whole list: it replaces the current one"`
		Instalments []StructureInstalment `json:"instalments" maxItems:"12" doc:"The whole list, in payment order"`
	}
}

type PublishFeeStructureInput struct {
	StructureID string `path:"structureId" format:"uuid"`
	Body        struct {
		Version int `json:"version" minimum:"1"`
	}
}

type DeleteFeeStructureInput struct {
	StructureID string `path:"structureId" format:"uuid"`
	Version     int    `query:"version" required:"true" minimum:"1"`
}

type CopyFeeStructuresInput struct {
	Body struct {
		FromYearID string `json:"fromYearId" format:"uuid"`
		ToYearID   string `json:"toYearId" format:"uuid"`
	}
}

type CopySkipped struct {
	StructureID string `json:"structureId" format:"uuid"`
	Reason      string `json:"reason" enum:"exists,programme_not_active,level_removed"`
}

type CopyFeeStructuresOutput struct {
	Body struct {
		Created []FeeStructure `json:"created"`
		Skipped []CopySkipped  `json:"skipped"`
	}
}

type PreviewLine struct {
	Code   string `json:"code"`
	Label  string `json:"label" doc:"In the caller's language"`
	Amount int64  `json:"amount" doc:"Whole XAF francs"`
}

type PreviewInstalment struct {
	Seq                int    `json:"seq"`
	Amount             int64  `json:"amount" doc:"Whole XAF francs; the instalments add up to the total"`
	DueOn              string `json:"dueOn" format:"date"`
	BlocksRegistration bool   `json:"blocksRegistration"`
}

type StructureCheck struct {
	Code string `json:"code" enum:"total_positive,instalments_total_100,due_dates_in_year,due_dates_in_order"`
	OK   bool   `json:"ok"`
}

type FeeStructurePreviewOutput struct {
	Body struct {
		Structure   FeeStructure        `json:"structure"`
		Lines       []PreviewLine       `json:"lines"`
		Total       int64               `json:"total" doc:"Whole XAF francs"`
		Instalments []PreviewInstalment `json:"instalments"`
		Checks      []StructureCheck    `json:"checks"`
		Ready       bool                `json:"ready" doc:"Every check passes: it can be published"`
	}
}

type FeeCoverageInput struct {
	AcademicYearID string `query:"academicYearId" required:"true" format:"uuid"`
}

type FeeCoverageCell struct {
	ProgrammeID   string  `json:"programmeId" format:"uuid"`
	ProgrammeCode string  `json:"programmeCode"`
	Level         int     `json:"level"`
	Category      string  `json:"category"`
	State         string  `json:"state" enum:"none,draft,published,published_with_draft"`
	PublishedID   *string `json:"publishedId,omitempty" format:"uuid"`
	DraftID       *string `json:"draftId,omitempty" format:"uuid"`
	Total         int64   `json:"total" doc:"Of the published structure, else the draft"`
}

type FeeCoverageOutput struct {
	Body struct {
		AcademicYear string            `json:"academicYear"`
		Categories   []string          `json:"categories"`
		Cells        []FeeCoverageCell `json:"cells"`
		Missing      int               `json:"missing" doc:"Cells with no published fees"`
	}
}

// ---------- operations ----------

var structureErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}

// RegisterFeeStructures adds the Bursar's fee structures (M17, Admin Flows A-09) to api.
func RegisterFeeStructures(api huma.API, svc *fee.Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tagFeeStructures},
			Metadata: map[string]any{"module": "M17"}, Summary: summary, Errors: structureErrors}
	}
	one := func(v fee.StructureView, err error) (*FeeStructureOutput, error) {
		if err != nil {
			return nil, err
		}
		return &FeeStructureOutput{Body: toFeeStructure(v)}, nil
	}

	create := op("createFeeStructure", http.MethodPost, "/v1/fee-structures", "Start a draft fee structure (Bursar)")
	create.DefaultStatus = http.StatusCreated
	create.Description = "Items and instalments are optional while drafting. `fee.structure_exists` (409): a draft or a " +
		"published structure already exists for this year, programme, level and category; change a published one with `new-version`."
	huma.Register(api, create, func(ctx context.Context, in *CreateFeeStructureInput) (*CreateFeeStructureOutput, error) {
		items, instalments, err := fromContents(in.Body.Items, in.Body.Instalments)
		if err != nil {
			return nil, err
		}
		var rules *fee.StructureRules
		if in.Body.Penalty != nil || in.Body.Holds != nil {
			holds := FeeHoldSettings{Blocks: []string{fee.BlockRegistration}}
			if in.Body.Holds != nil {
				holds = *in.Body.Holds
			}
			r := fromRules(in.Body.Penalty, holds)
			rules = &r
		}
		v, err := svc.CreateStructure(ctx, fee.StructureInput{YearID: uuid.MustParse(in.Body.AcademicYearID),
			ProgrammeID: uuid.MustParse(in.Body.ProgrammeID), Level: in.Body.Level, Category: in.Body.Category,
			Items: items, Instalments: instalments, Rules: rules})
		if err != nil {
			return nil, err
		}
		return &CreateFeeStructureOutput{Location: "/v1/fee-structures/" + v.ID.String(), Body: toFeeStructure(v)}, nil
	})

	huma.Register(api, op("listFeeStructures", http.MethodGet, "/v1/fee-structures", "List fee structures (Bursar, VC, Dean for their faculty)"),
		func(ctx context.Context, in *ListFeeStructuresInput) (*ListFeeStructuresOutput, error) {
			var f fee.StructureFilter
			if in.AcademicYearID != "" {
				id := uuid.MustParse(in.AcademicYearID)
				f.YearID = &id
			}
			if in.ProgrammeID != "" {
				id := uuid.MustParse(in.ProgrammeID)
				f.ProgrammeID = &id
			}
			if in.Level != 0 {
				f.Level = &in.Level
			}
			if in.Category != "" {
				f.Category = &in.Category
			}
			if in.Status != "" {
				st := fee.StructureStatus(in.Status)
				f.Status = &st
			}
			vs, err := svc.ListStructures(ctx, f)
			if err != nil {
				return nil, err
			}
			out := &ListFeeStructuresOutput{}
			out.Body.Items = make([]FeeStructure, 0, len(vs))
			for _, v := range vs {
				out.Body.Items = append(out.Body.Items, toFeeStructure(v))
			}
			return out, nil
		})

	coverage := op("getFeeStructureCoverage", http.MethodGet, "/v1/fee-structures/coverage", "A year's fee matrix: programme × level × category (Bursar, VC, Dean for their faculty)")
	coverage.Description = "Every active programme, level and category, with what is published or drafted. `missing` counts the cells with no published fees."
	huma.Register(api, coverage, func(ctx context.Context, in *FeeCoverageInput) (*FeeCoverageOutput, error) {
		c, err := svc.StructureCoverage(ctx, uuid.MustParse(in.AcademicYearID))
		if err != nil {
			return nil, err
		}
		out := &FeeCoverageOutput{}
		out.Body.AcademicYear, out.Body.Categories, out.Body.Missing = c.Year.Code, c.Categories, c.Missing
		out.Body.Cells = make([]FeeCoverageCell, 0, len(c.Cells))
		for _, x := range c.Cells {
			out.Body.Cells = append(out.Body.Cells, FeeCoverageCell{ProgrammeID: x.ProgrammeID.String(), ProgrammeCode: x.ProgrammeCode,
				Level: x.Level, Category: x.Category, State: coverageState(x), PublishedID: idString(x.Published),
				DraftID: idString(x.Draft), Total: int64(x.Total)})
		}
		return out, nil
	})

	cp := op("copyFeeStructures", http.MethodPost, "/v1/fee-structures/copy", "Draft a year's fees from another year's published ones (Bursar)")
	cp.Description = "Due dates move by the years between them. Anything already started for the target year is kept and listed in `skipped`."
	huma.Register(api, cp, func(ctx context.Context, in *CopyFeeStructuresInput) (*CopyFeeStructuresOutput, error) {
		r, err := svc.CopyStructures(ctx, uuid.MustParse(in.Body.FromYearID), uuid.MustParse(in.Body.ToYearID))
		if err != nil {
			return nil, err
		}
		out := &CopyFeeStructuresOutput{}
		out.Body.Created, out.Body.Skipped = make([]FeeStructure, 0, len(r.Created)), make([]CopySkipped, 0, len(r.Skipped))
		for _, v := range r.Created {
			out.Body.Created = append(out.Body.Created, toFeeStructure(v))
		}
		for _, x := range r.Skipped {
			out.Body.Skipped = append(out.Body.Skipped, CopySkipped{StructureID: x.StructureID.String(), Reason: x.Reason})
		}
		return out, nil
	})

	huma.Register(api, op("getFeeStructure", http.MethodGet, "/v1/fee-structures/{structureId}", "Get a fee structure (Bursar, VC, Dean for their faculty)"),
		func(ctx context.Context, in *FeeStructureIDInput) (*FeeStructureOutput, error) {
			return one(svc.GetStructure(ctx, uuid.MustParse(in.StructureID)))
		})

	update := op("updateFeeStructure", http.MethodPut, "/v1/fee-structures/{structureId}", "Replace a draft's items and instalments (Bursar)")
	update.Description = "A save that changes nothing returns it with the same version. A published structure answers `fee.structure_published_immutable`."
	huma.Register(api, update, func(ctx context.Context, in *UpdateFeeStructureInput) (*FeeStructureOutput, error) {
		items, instalments, err := fromContents(in.Body.Items, in.Body.Instalments)
		if err != nil {
			return nil, err
		}
		return one(svc.UpdateStructure(ctx, uuid.MustParse(in.StructureID), in.Body.Version, items, instalments))
	})

	rules := op("updateFeeStructureRules", http.MethodPut, "/v1/fee-structures/{structureId}/rules", "Set a draft's late penalty and fee-hold settings (Bursar)")
	rules.Description = "Snapshotted onto every invoice issued from the structure. Lift roles must be roles of the catalogue; " +
		"the Bursar is always added. A save that changes nothing returns it with the same version."
	huma.Register(api, rules, func(ctx context.Context, in *UpdateFeeStructureRulesInput) (*FeeStructureOutput, error) {
		return one(svc.UpdateStructureRules(ctx, uuid.MustParse(in.StructureID), in.Body.Version, fromRules(in.Body.Penalty, in.Body.Holds)))
	})

	del := op("deleteFeeStructure", http.MethodDelete, "/v1/fee-structures/{structureId}", "Delete a draft fee structure (Bursar)")
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *DeleteFeeStructureInput) (*struct{}, error) {
		return nil, svc.DeleteStructure(ctx, uuid.MustParse(in.StructureID), in.Version)
	})

	huma.Register(api, op("previewFeeStructure", http.MethodGet, "/v1/fee-structures/{structureId}/preview", "The sample invoice and what publishing still needs (Bursar, VC, Dean for their faculty)"),
		func(ctx context.Context, in *FeeStructureIDInput) (*FeeStructurePreviewOutput, error) {
			p, err := svc.PreviewStructure(ctx, uuid.MustParse(in.StructureID))
			if err != nil {
				return nil, err
			}
			out := &FeeStructurePreviewOutput{}
			b := &out.Body
			b.Structure, b.Total, b.Ready = toFeeStructure(p.Structure), int64(p.Total), p.Ready
			b.Lines, b.Instalments, b.Checks = make([]PreviewLine, 0, len(p.Lines)), make([]PreviewInstalment, 0, len(p.Instalments)), make([]StructureCheck, 0, len(p.Checks))
			for _, l := range p.Lines {
				b.Lines = append(b.Lines, PreviewLine{Code: l.Code, Label: l.Label, Amount: int64(l.Amount)})
			}
			for _, x := range p.Instalments {
				b.Instalments = append(b.Instalments, PreviewInstalment{Seq: x.Seq, Amount: int64(x.Amount), DueOn: x.DueOn.Format(time.DateOnly), BlocksRegistration: x.BlocksRegistration})
			}
			for _, c := range p.Checks {
				b.Checks = append(b.Checks, StructureCheck{Code: c.Code, OK: c.OK})
			}
			return out, nil
		})

	publish := op("publishFeeStructure", http.MethodPost, "/v1/fee-structures/{structureId}/publish", "Publish a draft; it replaces the version in force (Bursar)")
	publish.Description = "`fee.structure_incomplete` (422) lists the failed checks in `params.failed`. Invoices already issued keep their amounts."
	huma.Register(api, publish, func(ctx context.Context, in *PublishFeeStructureInput) (*FeeStructureOutput, error) {
		return one(svc.PublishStructure(ctx, uuid.MustParse(in.StructureID), in.Body.Version))
	})

	next := op("newFeeStructureVersion", http.MethodPost, "/v1/fee-structures/{structureId}/new-version", "Open a new draft from a published structure (Bursar)")
	next.DefaultStatus = http.StatusCreated
	huma.Register(api, next, func(ctx context.Context, in *FeeStructureIDInput) (*CreateFeeStructureOutput, error) {
		v, err := svc.NewStructureVersion(ctx, uuid.MustParse(in.StructureID))
		if err != nil {
			return nil, err
		}
		return &CreateFeeStructureOutput{Location: "/v1/fee-structures/" + v.ID.String(), Body: toFeeStructure(v)}, nil
	})
}

// ---------- mapping ----------

func coverageState(c fee.CoverageCell) string {
	switch {
	case c.Published != nil && c.Draft != nil:
		return "published_with_draft"
	case c.Published != nil:
		return "published"
	case c.Draft != nil:
		return "draft"
	}
	return "none"
}

func idString(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

func toFeeStructure(v fee.StructureView) FeeStructure {
	out := FeeStructure{ID: v.ID.String(), AcademicYearID: v.YearID.String(), AcademicYear: v.YearCode,
		ProgrammeID: v.ProgrammeID.String(), ProgrammeCode: v.ProgrammeCode, Level: v.Level, Category: v.Category,
		Number: v.Number, Status: string(v.Status), Phase: string(v.Phase), Total: int64(v.Total),
		Items: make([]StructureItem, 0, len(v.Items)), Instalments: make([]StructureInstalment, 0, len(v.Instalments)),
		Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, PublishedAt: v.PublishedAt, PublishedBy: idString(v.PublishedBy)}
	for _, it := range v.Items {
		out.Items = append(out.Items, StructureItem{Code: it.Code, Amount: int64(it.Amount)})
	}
	for _, in := range v.Instalments {
		out.Instalments = append(out.Instalments, StructureInstalment{Seq: in.Seq, Percent: float64(in.BasisPoints) / 100,
			DueOn: in.DueOn.Format(time.DateOnly), BlocksRegistration: in.BlocksRegistration})
	}
	out.Penalty, out.Holds = toRules(v.Rules)
	return out
}

func toRules(r fee.StructureRules) (*FeePenalty, FeeHoldSettings) {
	h := FeeHoldSettings{GraceDays: r.Holds.GraceDays, IgnoreBelow: int64(r.Holds.IgnoreBelow), Blocks: nonNilStrings(r.Holds.Blocks),
		LiftRoles: nonNilStrings(r.Holds.LiftRoles), Reasons: nonNilStrings(r.Holds.Reasons)}
	if p := r.Penalty; p != nil {
		return &FeePenalty{Amount: p.Amount, Type: string(p.Type), AfterDays: p.AfterDays, Mode: string(p.Mode), Cap: int64(p.Cap)}, h
	}
	return nil, h
}

func fromRules(p *FeePenalty, h FeeHoldSettings) fee.StructureRules {
	r := fee.StructureRules{Holds: fee.HoldSettings{GraceDays: h.GraceDays, IgnoreBelow: money.XAF(h.IgnoreBelow), Blocks: h.Blocks,
		LiftRoles: h.LiftRoles, Reasons: h.Reasons}}
	if p != nil {
		r.Penalty = &fee.Penalty{Amount: p.Amount, Type: fee.PenaltyType(p.Type), AfterDays: p.AfterDays, Mode: fee.PenaltyMode(p.Mode),
			Cap: money.XAF(p.Cap)}
	}
	return r
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func fromContents(items []StructureItem, instalments []StructureInstalment) ([]fee.StructureItem, []fee.StructureInstalment, error) {
	outItems := make([]fee.StructureItem, 0, len(items))
	for _, it := range items {
		outItems = append(outItems, fee.StructureItem{Code: it.Code, Amount: money.XAF(it.Amount)})
	}
	outInst := make([]fee.StructureInstalment, 0, len(instalments))
	for _, in := range instalments {
		bp := math.Round(in.Percent * 100)
		if math.Abs(in.Percent*100-bp) > 1e-6 {
			return nil, nil, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "instalments.percent", "rule": "at most two decimals"})
		}
		due, err := time.Parse(time.DateOnly, in.DueOn)
		if err != nil {
			return nil, nil, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "instalments.dueOn", "rule": "a date"})
		}
		outInst = append(outInst, fee.StructureInstalment{BasisPoints: int(bp), DueOn: due, BlocksRegistration: in.BlocksRegistration})
	}
	return outItems, outInst, nil
}
