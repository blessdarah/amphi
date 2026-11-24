package financehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/finance/hold"
	"unisys/internal/platform/apperr"
)

// ---------- wire types ----------

type HoldStudent struct {
	ID          string `json:"id" format:"uuid"`
	Matricule   string `json:"matricule" example:"24SC0040"`
	Name        string `json:"name"`
	ProgrammeID string `json:"programmeId" format:"uuid"`
	FacultyID   string `json:"facultyId" format:"uuid"`
	Level       int    `json:"level" example:"200"`
}

type HoldBlock struct {
	Code  string `json:"code" enum:"registration,results,transcripts,exams,hall"`
	Label string `json:"label" doc:"In the caller's language"`
}

type HowToLift struct {
	Key   string              `json:"key" doc:"i18n key"`
	Text  string              `json:"text" doc:"In the caller's language"`
	Clear *apperr.ClearAction `json:"clear,omitempty" doc:"pay_instalment (params invoiceId, seq) for a fee hold the system placed"`
}

type Hold struct {
	ID              string       `json:"id" format:"uuid"`
	StudentID       string       `json:"studentId" format:"uuid"`
	Student         *HoldStudent `json:"student,omitempty" doc:"Staff reads only"`
	Kind            string       `json:"kind" enum:"fee,documents,discipline,library,other" doc:"Where the hold comes from"`
	KindLabel       string       `json:"kindLabel"`
	Blocks          []HoldBlock  `json:"blocks" doc:"What the student can't do while it is active"`
	Origin          string       `json:"origin" enum:"system,staff" doc:"system: placed for an overdue instalment"`
	Source          string       `json:"source,omitempty" example:"0b4c…:1" doc:"<invoiceId>:<seq> for a fee hold the system placed"`
	Reason          string       `json:"reason" doc:"A reason code or the placer's words"`
	ReasonLabel     string       `json:"reasonLabel"`
	Note            string       `json:"note,omitempty" doc:"For the record; staff only"`
	Status          string       `json:"status" enum:"active,lifted"`
	PlacedAt        time.Time    `json:"placedAt"`
	PlacedBy        *string      `json:"placedBy,omitempty" format:"uuid" doc:"Absent: the system"`
	PlacedByName    string       `json:"placedByName,omitempty"`
	Until           *string      `json:"until,omitempty" format:"date" doc:"Last day in force; it lifts on its own after"`
	LiftedAt        *time.Time   `json:"liftedAt,omitempty"`
	LiftedBy        *string      `json:"liftedBy,omitempty" format:"uuid" doc:"Absent on a lifted hold: the system"`
	LiftedByName    string       `json:"liftedByName,omitempty"`
	LiftReason      string       `json:"liftReason,omitempty"`
	LiftReasonLabel string       `json:"liftReasonLabel,omitempty"`
	Lifters         []string     `json:"lifters" doc:"Roles that may lift it by hand"`
	HowToLift       HowToLift    `json:"howToLift"`
	Version         int          `json:"version" doc:"Send it back to lift (optimistic lock)"`
}

type HoldOutput struct{ Body Hold }

type HoldIDInput struct {
	HoldID string `path:"holdId" format:"uuid"`
}

type ListHoldsInput struct {
	Kind        string `query:"kind" enum:"fee,documents,discipline,library,other"`
	Block       string `query:"block" enum:"registration,results,transcripts,exams,hall"`
	Status      string `query:"status" enum:"active,lifted" doc:"The tab. Default: both, active first"`
	Origin      string `query:"origin" enum:"system,staff"`
	FacultyID   string `query:"facultyId" format:"uuid"`
	ProgrammeID string `query:"programmeId" format:"uuid"`
	StudentID   string `query:"studentId" format:"uuid"`
	Q           string `query:"q" maxLength:"100" doc:"Matricule prefix or part of the name"`
	Offset      int    `query:"offset" minimum:"0"`
	Limit       int    `query:"limit" minimum:"0" maximum:"200" doc:"Default 50"`
}

type HoldCounts struct {
	Active int            `json:"active"`
	Lifted int            `json:"lifted"`
	Kinds  map[string]int `json:"kinds" doc:"Active holds per kind, over every filter but kind and status"`
	System int            `json:"system" doc:"Active holds the system placed"`
	Staff  int            `json:"staff" doc:"Active holds staff placed"`
}

type ListHoldsOutput struct {
	Body struct {
		Items  []Hold     `json:"items"`
		Total  int        `json:"total" doc:"Matching the filter, every page"`
		Counts HoldCounts `json:"counts" doc:"For the tabs: over every filter but status"`
	}
}

type HoldsOutput struct {
	Body struct {
		Items []Hold `json:"items"`
	}
}

// PlaceFields is what placing a hold takes, one student or several.
type PlaceFields struct {
	Kind   string   `json:"kind" enum:"fee,documents,discipline,library,other"`
	Blocks []string `json:"blocks" minItems:"1" maxItems:"5" uniqueItems:"true" doc:"registration, results, transcripts, exams, hall"`
	Reason string   `json:"reason" minLength:"1" maxLength:"500" doc:"A reason code from place-options, or the placer's words for other"`
	Note   string   `json:"note,omitempty" maxLength:"2000" doc:"For the record; the student doesn't see it"`
	Until  string   `json:"until,omitempty" format:"date" doc:"Last day in force: it lifts on its own the day after"`
}

type PlaceHoldBody struct {
	StudentID string `json:"studentId" format:"uuid"`
	PlaceFields
}

type PlaceHoldInput struct{ Body PlaceHoldBody }

type CreateHoldOutput struct {
	Location string `header:"Location"`
	Body     Hold
}

type PlaceHoldsBody struct {
	StudentIDs []string `json:"studentIds" minItems:"1" maxItems:"200" uniqueItems:"true"`
	PlaceFields
}

type PlaceHoldsInput struct{ Body PlaceHoldsBody }

type LiftHoldInput struct {
	HoldID string `path:"holdId" format:"uuid"`
	Body   struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason" minLength:"1" maxLength:"500" doc:"A reason code from lift-options, or the lifter's words for other"`
	}
}

type LiftHoldsInput struct {
	Body struct {
		HoldIDs []string `json:"holdIds" minItems:"1" maxItems:"200" uniqueItems:"true"`
		Reason  string   `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type LiftRefusal struct {
	HoldID string `json:"holdId" format:"uuid"`
	Code   string `json:"code" example:"hold.not_lifter" doc:"i18n key"`
}

type LiftHoldsOutput struct {
	Body struct {
		Lifted  []string      `json:"lifted"`
		Refused []LiftRefusal `json:"refused"`
	}
}

type HoldOption struct {
	Code  string `json:"code"`
	Label string `json:"label" doc:"In the caller's language"`
}

type LiftOptionsOutput struct {
	Body struct {
		Hold    Hold         `json:"hold"`
		CanLift bool         `json:"canLift"`
		Why     string       `json:"why,omitempty" doc:"When canLift is false: hold.already_lifted, hold.not_lifter or access.denied"`
		Lifters []string     `json:"lifters" doc:"Roles that may lift it by hand"`
		Reasons []HoldOption `json:"reasons" doc:"other takes the lifter's words"`
	}
}

type PlaceKindOption struct {
	Kind    string       `json:"kind" enum:"fee,documents,discipline,library,other"`
	Label   string       `json:"label"`
	Reasons []HoldOption `json:"reasons" doc:"other takes the placer's words"`
	Lifters []string     `json:"lifters" doc:"Roles that may lift a hold of this kind"`
}

type PlaceOptionsOutput struct {
	Body struct {
		Kinds  []PlaceKindOption `json:"kinds" doc:"Only the kinds the caller may place; empty: none"`
		Blocks []HoldOption      `json:"blocks"`
	}
}

type StudentHoldsInput struct {
	ID string `path:"id" format:"uuid"`
}

type MyHoldsInput struct {
	Lifted bool `query:"lifted" doc:"Also the holds already lifted, newest first"`
}

// ---------- operations ----------

var holdErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}

// RegisterHolds adds holds (M17 second slice, LLD § 10.2) to api.
func RegisterHolds(api huma.API, svc *hold.Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tagHolds},
			Metadata: map[string]any{"module": "M17"}, Summary: summary, Errors: holdErrors}
	}
	one := func(v hold.View, err error) (*HoldOutput, error) {
		if err != nil {
			return nil, err
		}
		return &HoldOutput{Body: toHold(v)}, nil
	}

	list := op("listHolds", http.MethodGet, "/v1/holds", "The holds list (Bursar, cashier, Registrar, Director of Student Affairs)")
	list.Description = "Active holds first, then lifted ones, newest first. `counts` are for the tabs."
	huma.Register(api, list, func(ctx context.Context, in *ListHoldsInput) (*ListHoldsOutput, error) {
		f := hold.Filter{Q: in.Q, FacultyID: optUUID(in.FacultyID), ProgrammeID: optUUID(in.ProgrammeID), StudentID: optUUID(in.StudentID)}
		if in.Kind != "" {
			k := hold.Kind(in.Kind)
			f.Kind = &k
		}
		if in.Block != "" {
			b := hold.Block(in.Block)
			f.Block = &b
		}
		if in.Status != "" {
			st := hold.Status(in.Status)
			f.Status = &st
		}
		if in.Origin != "" {
			sys := in.Origin == hold.OriginSystem
			f.BySystem = &sys
		}
		p, err := svc.List(ctx, f, in.Offset, in.Limit)
		if err != nil {
			return nil, err
		}
		out := &ListHoldsOutput{}
		out.Body.Items, out.Body.Total = toHolds(p.Items), p.Total
		out.Body.Counts = HoldCounts{Active: p.Counts.Active, Lifted: p.Counts.Lifted, System: p.Counts.System, Staff: p.Counts.Staff,
			Kinds: map[string]int{}}
		for k, n := range p.Counts.Kinds {
			out.Body.Counts.Kinds[string(k)] = n
		}
		return out, nil
	})

	place := op("placeHold", http.MethodPost, "/v1/holds", "Place a hold by hand (Bursar, Registrar, Director of Student Affairs)")
	place.DefaultStatus = http.StatusCreated
	place.Description = "Each role places only some kinds (see `place-options`): `hold.not_placer` (403) otherwise. " +
		"The student is notified and sees the reason, not the note."
	huma.Register(api, place, func(ctx context.Context, in *PlaceHoldInput) (*CreateHoldOutput, error) {
		m, err := fromPlace(in.Body.PlaceFields)
		if err != nil {
			return nil, err
		}
		m.StudentID = uuid.MustParse(in.Body.StudentID)
		v, err := svc.Place(ctx, m)
		if err != nil {
			return nil, err
		}
		return &CreateHoldOutput{Location: "/v1/holds/" + v.ID.String(), Body: toHold(v)}, nil
	})

	bulkPlace := op("placeHolds", http.MethodPost, "/v1/holds/bulk-place", "Place the same hold on several students: all or none")
	bulkPlace.DefaultStatus = http.StatusCreated
	huma.Register(api, bulkPlace, func(ctx context.Context, in *PlaceHoldsInput) (*HoldsOutput, error) {
		m, err := fromPlace(in.Body.PlaceFields)
		if err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, 0, len(in.Body.StudentIDs))
		for _, s := range in.Body.StudentIDs {
			id, err := uuid.Parse(s)
			if err != nil {
				return nil, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "studentIds"})
			}
			ids = append(ids, id)
		}
		vs, err := svc.PlaceMany(ctx, ids, m)
		if err != nil {
			return nil, err
		}
		out := &HoldsOutput{}
		out.Body.Items = toHolds(vs)
		return out, nil
	})

	bulkLift := op("liftHolds", http.MethodPost, "/v1/holds/bulk-lift", "Lift several holds with one reason")
	bulkLift.Description = "Each hold on its own: those the caller may not lift (or already lifted) come back in `refused`."
	huma.Register(api, bulkLift, func(ctx context.Context, in *LiftHoldsInput) (*LiftHoldsOutput, error) {
		ids := make([]uuid.UUID, 0, len(in.Body.HoldIDs))
		for _, s := range in.Body.HoldIDs {
			id, err := uuid.Parse(s)
			if err != nil {
				return nil, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "holdIds"})
			}
			ids = append(ids, id)
		}
		r, err := svc.LiftMany(ctx, ids, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		out := &LiftHoldsOutput{}
		out.Body.Lifted, out.Body.Refused = make([]string, 0, len(r.Lifted)), make([]LiftRefusal, 0, len(r.Refused))
		for _, id := range r.Lifted {
			out.Body.Lifted = append(out.Body.Lifted, id.String())
		}
		for _, x := range r.Refused {
			out.Body.Refused = append(out.Body.Refused, LiftRefusal{HoldID: x.ID.String(), Code: x.Code})
		}
		return out, nil
	})

	opts := op("getHoldPlaceOptions", http.MethodGet, "/v1/holds/place-options", "What the caller may place: kinds, their reasons, blocks")
	huma.Register(api, opts, func(ctx context.Context, _ *struct{}) (*PlaceOptionsOutput, error) {
		o, err := svc.PlaceOptions(ctx)
		if err != nil {
			return nil, err
		}
		out := &PlaceOptionsOutput{}
		out.Body.Kinds, out.Body.Blocks = make([]PlaceKindOption, 0, len(o.Kinds)), toOptions(o.Blocks)
		for _, k := range o.Kinds {
			out.Body.Kinds = append(out.Body.Kinds, PlaceKindOption{Kind: string(k.Kind), Label: k.Label, Reasons: toOptions(k.Reasons), Lifters: k.Lifters})
		}
		return out, nil
	})

	huma.Register(api, op("getHold", http.MethodGet, "/v1/holds/{holdId}", "One hold"),
		func(ctx context.Context, in *HoldIDInput) (*HoldOutput, error) {
			return one(svc.Get(ctx, uuid.MustParse(in.HoldID)))
		})

	lift := op("liftHold", http.MethodPost, "/v1/holds/{holdId}/lift", "Lift a hold by hand, with a reason")
	lift.Description = "A fee hold the system placed: a role among its lift roles, the Bursar always. A hold staff placed: " +
		"whoever may place its kind. `hold.not_lifter` (403) otherwise; `hold.already_lifted` (409)."
	huma.Register(api, lift, func(ctx context.Context, in *LiftHoldInput) (*HoldOutput, error) {
		return one(svc.Lift(ctx, uuid.MustParse(in.HoldID), in.Body.Version, in.Body.Reason))
	})

	huma.Register(api, op("getHoldLiftOptions", http.MethodGet, "/v1/holds/{holdId}/lift-options", "Whether the caller may lift a hold, who may, and the reasons offered"),
		func(ctx context.Context, in *HoldIDInput) (*LiftOptionsOutput, error) {
			o, err := svc.LiftOptions(ctx, uuid.MustParse(in.HoldID))
			if err != nil {
				return nil, err
			}
			out := &LiftOptionsOutput{}
			out.Body.Hold, out.Body.CanLift, out.Body.Why = toHold(o.Hold), o.CanLift, o.Why
			out.Body.Lifters, out.Body.Reasons = o.Lifters, toOptions(o.Reasons)
			return out, nil
		})

	huma.Register(api, op("listStudentHolds", http.MethodGet, "/v1/students/{id}/holds", "A student's holds, active first, then lifted ones"),
		func(ctx context.Context, in *StudentHoldsInput) (*HoldsOutput, error) {
			vs, err := svc.ForStudent(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, err
			}
			out := &HoldsOutput{}
			out.Body.Items = toHolds(vs)
			return out, nil
		})

	mine := op("getMyHolds", http.MethodGet, "/v1/me/holds", "My holds: what each blocks and how to lift it")
	mine.Description = "`student.not_found` (404) means the caller has no student record in this institution."
	huma.Register(api, mine, func(ctx context.Context, in *MyHoldsInput) (*HoldsOutput, error) {
		vs, err := svc.Mine(ctx, in.Lifted)
		if err != nil {
			return nil, err
		}
		out := &HoldsOutput{}
		out.Body.Items = toHolds(vs)
		return out, nil
	})
}

// ---------- mapping ----------

func fromPlace(p PlaceFields) (hold.Manual, error) {
	m := hold.Manual{Kind: hold.Kind(p.Kind), Reason: p.Reason, Note: p.Note}
	for _, b := range p.Blocks {
		m.Blocks = append(m.Blocks, hold.Block(b))
	}
	if p.Until != "" {
		d, err := time.Parse(dateOnly, p.Until)
		if err != nil {
			return hold.Manual{}, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "until"})
		}
		m.Until = &d
	}
	return m, nil
}

func toHolds(vs []hold.View) []Hold {
	out := make([]Hold, 0, len(vs))
	for _, v := range vs {
		out = append(out, toHold(v))
	}
	return out
}

func toHold(v hold.View) Hold {
	h := Hold{ID: v.ID.String(), StudentID: v.StudentID.String(), Kind: string(v.Kind), KindLabel: v.KindLabel, Origin: v.Origin,
		Reason: v.Reason, ReasonLabel: v.ReasonLabel, Note: v.Note, Status: string(v.Status), PlacedAt: v.PlacedAt.UTC(),
		PlacedByName: v.PlacedByName, LiftedByName: v.LiftedByName, LiftReason: v.LiftReason, LiftReasonLabel: v.LiftReasonLabel,
		Lifters: v.Lifters, Version: v.Version, Blocks: make([]HoldBlock, 0, len(v.Blocks)),
		HowToLift: HowToLift{Key: v.HowToLift.Key, Text: v.HowToLift.Text, Clear: v.HowToLift.Clear}}
	if v.SourceType == hold.SourceInstalment {
		h.Source = v.SourceRef
	}
	for i, b := range v.Blocks {
		lbl := ""
		if i < len(v.BlockLabels) {
			lbl = v.BlockLabels[i]
		}
		h.Blocks = append(h.Blocks, HoldBlock{Code: string(b), Label: lbl})
	}
	if s := v.Student; s != nil {
		h.Student = &HoldStudent{ID: s.ID.String(), Matricule: s.Matricule, Name: s.Name, ProgrammeID: s.ProgrammeID.String(),
			FacultyID: s.FacultyID.String(), Level: s.Level}
	}
	if v.PlacedBy != nil {
		s := v.PlacedBy.String()
		h.PlacedBy = &s
	}
	if v.LiftedBy != nil {
		s := v.LiftedBy.String()
		h.LiftedBy = &s
	}
	if v.Until != nil {
		s := v.Until.Format(dateOnly)
		h.Until = &s
	}
	if v.LiftedAt != nil {
		t := v.LiftedAt.UTC()
		h.LiftedAt = &t
	}
	if h.Lifters == nil {
		h.Lifters = []string{}
	}
	return h
}

func toOptions(os []hold.Option) []HoldOption {
	out := make([]HoldOption, 0, len(os))
	for _, o := range os {
		out = append(out, HoldOption{Code: o.Code, Label: o.Label})
	}
	return out
}

func optUUID(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id := uuid.MustParse(s)
	return &id
}
