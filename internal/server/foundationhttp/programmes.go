package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/programme"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type ProgrammeOption struct {
	Code      string `json:"code" minLength:"1" maxLength:"10" example:"AI" doc:"Unique within the programme; upper-cased"`
	NameEN    string `json:"nameEn" minLength:"1" maxLength:"200" example:"Artificial Intelligence"`
	NameFR    string `json:"nameFr" minLength:"1" maxLength:"200" example:"Intelligence artificielle"`
	FromLevel int    `json:"fromLevel" minimum:"1" maximum:"8" example:"3" doc:"Level from which students choose it"`
}

type Programme struct {
	ID                        string            `json:"id" format:"uuid"`
	DepartmentID              string            `json:"departmentId" format:"uuid" doc:"Owning department"`
	ContributingDepartmentIDs []string          `json:"contributingDepartmentIds" doc:"Departments that supply courses (joint programmes)"`
	Code                      string            `json:"code" example:"BSC-CSC"`
	Name                      string            `json:"name" doc:"In the caller's language"`
	NameEN                    string            `json:"nameEn"`
	NameFR                    string            `json:"nameFr"`
	Cycle                     string            `json:"cycle" enum:"licence,master,doctorat"`
	QualificationEN           string            `json:"qualificationEn" example:"Bachelor of Science"`
	QualificationFR           string            `json:"qualificationFr" example:"Licence en Sciences"`
	Levels                    int               `json:"levels" example:"3"`
	TotalCredits              int               `json:"totalCredits" example:"180"`
	Mode                      string            `json:"mode" enum:"full_time,part_time,evening,distance"`
	MinSemesterCredits        *int              `json:"minSemesterCredits,omitempty" doc:"Absent: the academic rules' default"`
	MaxSemesterCredits        *int              `json:"maxSemesterCredits,omitempty" doc:"Absent: the academic rules' default"`
	Options                   []ProgrammeOption `json:"options" doc:"Empty in lists; filled when you get one programme"`
	Status                    string            `json:"status" enum:"draft,active,closed,retired"`
	Version                   int               `json:"version" doc:"Send this back when you change the programme"`
	CreatedAt                 time.Time         `json:"createdAt"`
	UpdatedAt                 time.Time         `json:"updatedAt"`
	ActivatedAt               *time.Time        `json:"activatedAt,omitempty"`
	ClosedAt                  *time.Time        `json:"closedAt,omitempty"`
	RetiredAt                 *time.Time        `json:"retiredAt,omitempty"`
}

type ProgrammeOutput struct{ Body Programme }

type CreateProgrammeInput struct {
	Body struct {
		DepartmentID              string            `json:"departmentId" format:"uuid" doc:"Owning department (active)"`
		ContributingDepartmentIDs []string          `json:"contributingDepartmentIds,omitempty" maxItems:"10" doc:"Other active departments that supply courses"`
		Code                      string            `json:"code" minLength:"2" maxLength:"40" example:"BSC-CSC" doc:"Unique in the institution; upper-cased, spaces become hyphens"`
		NameEN                    string            `json:"nameEn" minLength:"1" maxLength:"200" example:"BSc Computer Science"`
		NameFR                    string            `json:"nameFr" minLength:"1" maxLength:"200" example:"Licence en Informatique"`
		Cycle                     string            `json:"cycle" enum:"licence,master,doctorat"`
		QualificationEN           string            `json:"qualificationEn" minLength:"1" maxLength:"200" example:"Bachelor of Science"`
		QualificationFR           string            `json:"qualificationFr" minLength:"1" maxLength:"200" example:"Licence en Sciences"`
		Levels                    int               `json:"levels" minimum:"1" maximum:"8" example:"3"`
		TotalCredits              int               `json:"totalCredits" minimum:"1" maximum:"600" example:"180"`
		Mode                      string            `json:"mode,omitempty" enum:"full_time,part_time,evening,distance" default:"full_time"`
		MinSemesterCredits        *int              `json:"minSemesterCredits,omitempty" minimum:"0" maximum:"60"`
		MaxSemesterCredits        *int              `json:"maxSemesterCredits,omitempty" minimum:"1" maximum:"60"`
		Options                   []ProgrammeOption `json:"options,omitempty" maxItems:"20"`
	}
}

type CreateProgrammeOutput struct {
	Location string `header:"Location"`
	Body     Programme
}

type ListProgrammesInput struct {
	DepartmentID string `query:"departmentId" format:"uuid" doc:"Only this department's programmes"`
	Status       string `query:"status" enum:"draft,active,closed,retired" doc:"Default: all"`
	Cycle        string `query:"cycle" enum:"licence,master,doctorat"`
	Q            string `query:"q" maxLength:"100" doc:"Code prefix, or part of the English or French name"`
	Limit        int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After        string `query:"after" maxLength:"40" doc:"nextAfter from the previous page"`
}

type ProgrammePage struct {
	Items     []Programme `json:"items"`
	NextAfter string      `json:"nextAfter,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListProgrammesOutput struct{ Body ProgrammePage }

type ProgrammeIDInput struct {
	ProgrammeID string `path:"programmeId" format:"uuid"`
}

type UpdateProgrammeInput struct {
	ProgrammeID string `path:"programmeId" format:"uuid"`
	Body        struct {
		Version                   int                `json:"version" minimum:"1" doc:"The version you last read"`
		NameEN                    *string            `json:"nameEn,omitempty" minLength:"1" maxLength:"200"`
		NameFR                    *string            `json:"nameFr,omitempty" minLength:"1" maxLength:"200"`
		QualificationEN           *string            `json:"qualificationEn,omitempty" minLength:"1" maxLength:"200"`
		QualificationFR           *string            `json:"qualificationFr,omitempty" minLength:"1" maxLength:"200"`
		Mode                      *string            `json:"mode,omitempty" enum:"full_time,part_time,evening,distance"`
		ContributingDepartmentIDs *[]string          `json:"contributingDepartmentIds,omitempty" maxItems:"10" doc:"Replaces the whole list"`
		Cycle                     *string            `json:"cycle,omitempty" enum:"licence,master,doctorat" doc:"Draft only"`
		Levels                    *int               `json:"levels,omitempty" minimum:"1" maximum:"8" doc:"Draft only"`
		TotalCredits              *int               `json:"totalCredits,omitempty" minimum:"1" maximum:"600" doc:"Draft only"`
		MinSemesterCredits        *int               `json:"minSemesterCredits,omitempty" minimum:"0" maximum:"60" doc:"Draft only"`
		MaxSemesterCredits        *int               `json:"maxSemesterCredits,omitempty" minimum:"1" maximum:"60" doc:"Draft only"`
		ClearSemesterCredits      bool               `json:"clearSemesterCredits,omitempty" doc:"Draft only: go back to the academic rules' default limits"`
		Options                   *[]ProgrammeOption `json:"options,omitempty" maxItems:"20" doc:"Draft only; replaces the whole list"`
	}
}

type ProgrammeVersionInput struct {
	ProgrammeID string `path:"programmeId" format:"uuid"`
	Body        struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	}
}

type DeleteProgrammeInput struct {
	ProgrammeID string `path:"programmeId" format:"uuid"`
	Version     int    `query:"version" required:"true" minimum:"1" doc:"The version you last read"`
}

// ---------- operations ----------

// RegisterProgrammes adds the programme operations (M02) to api.
func RegisterProgrammes(api huma.API, programmes *programme.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "createProgramme", Method: http.MethodPost, Path: "/v1/programmes", Tags: []string{tagProgrammes},
		Summary: "Create a programme (HOD of the department, or the faculty's Vice-Dean for programmes)",
		Description: "It starts as a `draft` for the Dean to approve. While the institution is being set up (onboarding) " +
			"it is `active` straight away: its programmes already run.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *CreateProgrammeInput) (*CreateProgrammeOutput, error) {
		b := in.Body
		p, err := programmes.Create(ctx, uuid.MustParse(b.DepartmentID), b.Code, programme.Details{
			NameEN: b.NameEN, NameFR: b.NameFR, Cycle: programme.Cycle(b.Cycle), QualEN: b.QualificationEN,
			QualFR: b.QualificationFR, Levels: b.Levels, TotalCredits: b.TotalCredits, Mode: programme.Mode(b.Mode),
			MinSemesterCredits: b.MinSemesterCredits, MaxSemesterCredits: b.MaxSemesterCredits,
			Options: fromOptions(b.Options), Contributors: uuids(b.ContributingDepartmentIDs),
		})
		if err != nil {
			return nil, err
		}
		return &CreateProgrammeOutput{Location: "/v1/programmes/" + p.ID.String(), Body: toProgramme(ctx, p)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listProgrammes", Method: http.MethodGet, Path: "/v1/programmes", Tags: []string{tagProgrammes},
		Summary: "Browse programmes (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListProgrammesInput) (*ListProgrammesOutput, error) {
		f := programme.Filter{Query: in.Q}
		if in.DepartmentID != "" {
			id := uuid.MustParse(in.DepartmentID)
			f.DepartmentID = &id
		}
		if in.Status != "" {
			s := programme.Status(in.Status)
			f.Status = &s
		}
		if in.Cycle != "" {
			c := programme.Cycle(in.Cycle)
			f.Cycle = &c
		}
		if in.After != "" {
			f.After = &in.After
		}
		p, err := programmes.List(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := ProgrammePage{Items: make([]Programme, 0, len(p.Items))}
		for _, it := range p.Items {
			out.Items = append(out.Items, toProgramme(ctx, it))
		}
		if p.NextAfter != nil {
			out.NextAfter = *p.NextAfter
		}
		return &ListProgrammesOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getProgramme", Method: http.MethodGet, Path: "/v1/programmes/{programmeId}", Tags: []string{tagProgrammes},
		Summary: "Get one programme with its options and contributing departments (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *ProgrammeIDInput) (*ProgrammeOutput, error) {
		p, err := programmes.Get(ctx, uuid.MustParse(in.ProgrammeID))
		if err != nil {
			return nil, err
		}
		return &ProgrammeOutput{Body: toProgramme(ctx, p)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateProgramme", Method: http.MethodPatch, Path: "/v1/programmes/{programmeId}", Tags: []string{tagProgrammes},
		Summary: "Edit a programme; send only what changes",
		Description: "Names, qualification, mode and contributing departments can change until the programme is retired. " +
			"Its structure (cycle, levels, total credits, semester credit limits, options) only while it is a draft: " +
			"afterwards `programme.structure_locked` (409). The code never changes.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *UpdateProgrammeInput) (*ProgrammeOutput, error) {
		b := in.Body
		c := programme.Changes{NameEN: b.NameEN, NameFR: b.NameFR, QualEN: b.QualificationEN, QualFR: b.QualificationFR,
			Levels: b.Levels, TotalCredits: b.TotalCredits}
		if b.Mode != nil {
			m := programme.Mode(*b.Mode)
			c.Mode = &m
		}
		if b.Cycle != nil {
			cy := programme.Cycle(*b.Cycle)
			c.Cycle = &cy
		}
		if b.ContributingDepartmentIDs != nil {
			ids := uuids(*b.ContributingDepartmentIDs)
			c.Contributors = &ids
		}
		if b.Options != nil {
			opts := fromOptions(*b.Options)
			c.Options = &opts
		}
		if b.ClearSemesterCredits {
			var none *int
			c.MinSemesterCredits, c.MaxSemesterCredits = &none, &none
		}
		if b.MinSemesterCredits != nil {
			c.MinSemesterCredits = &b.MinSemesterCredits
		}
		if b.MaxSemesterCredits != nil {
			c.MaxSemesterCredits = &b.MaxSemesterCredits
		}
		p, err := programmes.Update(ctx, uuid.MustParse(in.ProgrammeID), b.Version, c)
		if err != nil {
			return nil, err
		}
		return &ProgrammeOutput{Body: toProgramme(ctx, p)}, nil
	})

	transition := func(id, path, summary, description string, run func(ctx context.Context, id uuid.UUID, version int, reason string) (programme.Programme, error)) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: "/v1/programmes/{programmeId}/" + path, Tags: []string{tagProgrammes},
			Summary: summary, Description: description, Errors: manageErrors,
		}, func(ctx context.Context, in *ProgrammeVersionInput) (*ProgrammeOutput, error) {
			p, err := run(ctx, uuid.MustParse(in.ProgrammeID), in.Body.Version, in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &ProgrammeOutput{Body: toProgramme(ctx, p)}, nil
		})
	}
	transition("activateProgramme", "activate", "Approve a draft, or reopen a closed programme (Dean of the faculty)",
		"`programme.wrong_status` (409) carries `params.status` and `params.allowed`.",
		func(ctx context.Context, id uuid.UUID, v int, _ string) (programme.Programme, error) {
			return programmes.Activate(ctx, id, v)
		})
	transition("closeProgramme", "close", "Close an active programme to new intake (Dean of the faculty)",
		"Students already enrolled carry on until they finish.", programmes.Close)
	transition("retireProgramme", "retire", "Retire a programme nobody studies any more (Dean of the faculty)",
		"Refused while students are still studying in it (`programme.has_students`, `params.currentStudents`). "+
			"A retired programme is kept for history and its code stays reserved.", programmes.Retire)

	huma.Register(api, huma.Operation{
		OperationID: "deleteProgramme", Method: http.MethodDelete, Path: "/v1/programmes/{programmeId}", Tags: []string{tagProgrammes},
		Summary:       "Delete a draft programme (HOD or Vice-Dean for programmes)",
		Description:   "Only drafts: once a programme has been active, close or retire it instead. A deleted draft's code can be used again.",
		DefaultStatus: http.StatusNoContent,
		Errors:        manageErrors,
	}, func(ctx context.Context, in *DeleteProgrammeInput) (*struct{}, error) {
		return nil, programmes.Delete(ctx, uuid.MustParse(in.ProgrammeID), in.Version)
	})
}

// ---------- mapping ----------

func toProgramme(ctx context.Context, p programme.Programme) Programme {
	out := Programme{
		ID: p.ID.String(), DepartmentID: p.DepartmentID.String(), ContributingDepartmentIDs: make([]string, 0, len(p.Contributors)),
		Code: p.Code, Name: p.Name(i18n.LocaleFrom(ctx)), NameEN: p.NameEN, NameFR: p.NameFR, Cycle: string(p.Cycle),
		QualificationEN: p.QualEN, QualificationFR: p.QualFR, Levels: p.Levels, TotalCredits: p.TotalCredits,
		Mode: string(p.Mode), MinSemesterCredits: p.MinSemesterCredits, MaxSemesterCredits: p.MaxSemesterCredits,
		Options: make([]ProgrammeOption, 0, len(p.Options)), Status: string(p.Status), Version: p.Version,
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
		ActivatedAt: utc(p.ActivatedAt), ClosedAt: utc(p.ClosedAt), RetiredAt: utc(p.RetiredAt),
	}
	for _, d := range p.Contributors {
		out.ContributingDepartmentIDs = append(out.ContributingDepartmentIDs, d.String())
	}
	for _, o := range p.Options {
		out.Options = append(out.Options, ProgrammeOption(o))
	}
	return out
}

func fromOptions(in []ProgrammeOption) []programme.Option {
	out := make([]programme.Option, 0, len(in))
	for _, o := range in {
		out = append(out, programme.Option(o))
	}
	return out
}

// uuids parses ids that huma has not checked one by one (array items); a bad one becomes
// uuid.Nil, which the service reports as an unknown department.
func uuids(in []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(in))
	for _, s := range in {
		id, _ := uuid.Parse(s)
		out = append(out, id)
	}
	return out
}
