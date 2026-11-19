package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/orgunit"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type Faculty struct {
	ID         string     `json:"id" format:"uuid"`
	Type       string     `json:"type" enum:"faculty,school"`
	Code       string     `json:"code" example:"SC"`
	Name       string     `json:"name" doc:"In the caller's language"`
	NameEN     string     `json:"nameEn"`
	NameFR     string     `json:"nameFr"`
	Status     string     `json:"status" enum:"proposed,active,archived,refused"`
	Version    int        `json:"version" doc:"Send this back when you rename, approve, refuse or archive it"`
	ProposedBy string     `json:"proposedBy,omitempty" format:"uuid" doc:"User who proposed it; can't approve or refuse it"`
	DecidedAt  *time.Time `json:"decidedAt,omitempty" doc:"When the VC approved or refused it"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	UnitDetails
}

type FacultyOutput struct{ Body Faculty }

type CreateFacultyInput struct {
	Body struct {
		Type   string `json:"type,omitempty" enum:"faculty,school" default:"faculty"`
		Code   string `json:"code" minLength:"2" maxLength:"8" example:"LAW" doc:"Unique across the institution (BR-FND-001); upper-cased"`
		NameEN string `json:"nameEn" minLength:"1" maxLength:"200" example:"Faculty of Law"`
		NameFR string `json:"nameFr" minLength:"1" maxLength:"200" example:"Faculté de Droit"`
		NewUnitDetails
	}
}

type CreateFacultyOutput struct {
	Location string `header:"Location"`
	Body     Faculty
}

type ListFacultiesInput struct {
	Type   string `query:"type" enum:"faculty,school" doc:"Default: both"`
	Status string `query:"status" enum:"proposed,active,archived,refused" doc:"Default: all"`
	Q      string `query:"q" maxLength:"100" doc:"Code prefix, or part of the English or French name"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After  string `query:"after" maxLength:"8" doc:"nextAfter from the previous page"`
}

type FacultyPage struct {
	Items     []Faculty `json:"items"`
	NextAfter string    `json:"nextAfter,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListFacultiesOutput struct{ Body FacultyPage }

type FacultyIDInput struct {
	FacultyID string `path:"facultyId" format:"uuid"`
}

type EditFacultyInput struct {
	FacultyID string `path:"facultyId" format:"uuid"`
	Body      EditUnitBody
}

type ApproveFacultyInput struct {
	FacultyID string `path:"facultyId" format:"uuid"`
	Body      struct {
		Version int `json:"version" minimum:"1" doc:"The version you last read"`
	}
}

type ReasonInput struct {
	FacultyID string `path:"facultyId" format:"uuid"`
	Body      struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log. Required to refuse"`
	}
}

// ---------- operations ----------

// RegisterFaculties adds the faculty and school operations (M01 structure) to api.
func RegisterFaculties(api huma.API, units *orgunit.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "createFaculty", Method: http.MethodPost, Path: "/v1/faculties", Tags: []string{tagFaculties},
		Summary: "Create a faculty or school (registrar)",
		Description: "While the institution is being set up (onboarding), the faculty is `active` straight away: " +
			"its structure already exists. Once the institution is live, it is `proposed` and the VC approves it; " +
			"no departments can be created under it until then." + onboardingNote,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *CreateFacultyInput) (*CreateFacultyOutput, error) {
		b := in.Body
		d, err := b.details()
		if err != nil {
			return nil, err
		}
		u, err := units.CreateFaculty(ctx, orgunit.Type(b.Type), b.Code, b.NameEN, b.NameFR, d)
		if err != nil {
			return nil, err
		}
		return &CreateFacultyOutput{Location: "/v1/faculties/" + u.ID.String(), Body: toFaculty(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listFaculties", Method: http.MethodGet, Path: "/v1/faculties", Tags: []string{tagFaculties},
		Summary: "Browse faculties and schools (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListFacultiesInput) (*ListFacultiesOutput, error) {
		f := orgunit.Filter{Query: in.Q}
		if in.Type != "" {
			f.Types = []orgunit.Type{orgunit.Type(in.Type)}
		}
		if in.Status != "" {
			s := orgunit.Status(in.Status)
			f.Status = &s
		}
		if in.After != "" {
			f.After = &in.After
		}
		p, err := units.ListFaculties(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := FacultyPage{Items: make([]Faculty, 0, len(p.Items))}
		for _, u := range p.Items {
			out.Items = append(out.Items, toFaculty(ctx, u))
		}
		if p.NextAfter != nil {
			out.NextAfter = *p.NextAfter
		}
		return &ListFacultiesOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getFaculty", Method: http.MethodGet, Path: "/v1/faculties/{facultyId}", Tags: []string{tagFaculties},
		Summary: "Get one faculty or school (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *FacultyIDInput) (*FacultyOutput, error) {
		u, err := units.GetFaculty(ctx, uuid.MustParse(in.FacultyID))
		if err != nil {
			return nil, err
		}
		return &FacultyOutput{Body: toFaculty(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "editFaculty", Method: http.MethodPatch, Path: "/v1/faculties/{facultyId}", Tags: []string{tagFaculties},
		Summary:     "Rename an active or proposed faculty, or change its founding date or colour (registrar)",
		Description: "The code can't change. Send only what changes; an empty `established` or `colour` clears it." + onboardingNote,
		Errors:      manageErrors,
	}, func(ctx context.Context, in *EditFacultyInput) (*FacultyOutput, error) {
		ch, err := in.Body.changes()
		if err != nil {
			return nil, err
		}
		u, err := units.EditFaculty(ctx, uuid.MustParse(in.FacultyID), in.Body.Version, ch)
		if err != nil {
			return nil, err
		}
		return &FacultyOutput{Body: toFaculty(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approveFaculty", Method: http.MethodPost, Path: "/v1/faculties/{facultyId}/approve", Tags: []string{tagFaculties},
		Summary:     "Approve a proposed faculty (Vice-Chancellor); it becomes active",
		Description: "`orgunit.own_proposal` (403) means you proposed it yourself: someone else must decide.",
		Errors:      manageErrors,
	}, func(ctx context.Context, in *ApproveFacultyInput) (*FacultyOutput, error) {
		u, err := units.ApproveFaculty(ctx, uuid.MustParse(in.FacultyID), in.Body.Version)
		if err != nil {
			return nil, err
		}
		return &FacultyOutput{Body: toFaculty(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "refuseFaculty", Method: http.MethodPost, Path: "/v1/faculties/{facultyId}/refuse", Tags: []string{tagFaculties},
		Summary:     "Refuse a proposed faculty (Vice-Chancellor), with a reason",
		Description: "A refused proposal never became a unit, so its code can be proposed again.",
		Errors:      manageErrors,
	}, func(ctx context.Context, in *ReasonInput) (*FacultyOutput, error) {
		u, err := units.RefuseFaculty(ctx, uuid.MustParse(in.FacultyID), in.Body.Version, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		return &FacultyOutput{Body: toFaculty(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "archiveFaculty", Method: http.MethodPost, Path: "/v1/faculties/{facultyId}/archive", Tags: []string{tagFaculties},
		Summary: "Archive a faculty with no active departments and no current students (registrar)",
		Description: "Units are archived, never deleted. `orgunit.in_use` (409) carries `params.activeDepartments` and " +
			"`params.currentStudents`: archive or move those departments, and let the students finish or move, first." + onboardingNote,
		Errors: manageErrors,
	}, func(ctx context.Context, in *ReasonInput) (*FacultyOutput, error) {
		u, err := units.ArchiveFaculty(ctx, uuid.MustParse(in.FacultyID), in.Body.Version, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		return &FacultyOutput{Body: toFaculty(ctx, u)}, nil
	})
}

func toFaculty(ctx context.Context, u orgunit.Unit) Faculty {
	f := Faculty{
		ID: u.ID.String(), Type: string(u.Type), Code: u.Code, Name: u.Name(i18n.LocaleFrom(ctx)),
		NameEN: u.NameEN, NameFR: u.NameFR, Status: string(u.Status), Version: u.Version,
		DecidedAt: utc(u.DecidedAt), CreatedAt: u.CreatedAt.UTC(), UpdatedAt: u.UpdatedAt.UTC(), ArchivedAt: utc(u.ArchivedAt),
		UnitDetails: toDetails(u),
	}
	if u.ProposedBy != nil {
		f.ProposedBy = u.ProposedBy.String()
	}
	return f
}
