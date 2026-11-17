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

type Department struct {
	ID         string     `json:"id" format:"uuid"`
	FacultyID  string     `json:"facultyId" format:"uuid" doc:"Parent faculty or school"`
	Code       string     `json:"code" example:"CSC"`
	Name       string     `json:"name" doc:"In the caller's language"`
	NameEN     string     `json:"nameEn"`
	NameFR     string     `json:"nameFr"`
	Status     string     `json:"status" enum:"active,archived"`
	Version    int        `json:"version" doc:"Send this back when you rename or archive the department"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
}

type DepartmentOutput struct{ Body Department }

type CreateDepartmentInput struct {
	Body struct {
		FacultyID string `json:"facultyId" format:"uuid" doc:"An active faculty or school"`
		Code      string `json:"code" minLength:"2" maxLength:"8" example:"CSC" doc:"Unique across the institution (BR-FND-001); upper-cased"`
		NameEN    string `json:"nameEn" minLength:"1" maxLength:"200" example:"Computer Science"`
		NameFR    string `json:"nameFr" minLength:"1" maxLength:"200" example:"Informatique"`
	}
}

type CreateDepartmentOutput struct {
	Location string `header:"Location"`
	Body     Department
}

type ListDepartmentsInput struct {
	FacultyID string `query:"facultyId" format:"uuid" doc:"Only this faculty's departments"`
	Status    string `query:"status" enum:"active,archived" doc:"Default: both"`
	Q         string `query:"q" maxLength:"100" doc:"Code prefix, or part of the English or French name"`
	Limit     int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After     string `query:"after" maxLength:"8" doc:"nextAfter from the previous page"`
}

type DepartmentPage struct {
	Items     []Department `json:"items"`
	NextAfter string       `json:"nextAfter,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListDepartmentsOutput struct{ Body DepartmentPage }

type DepartmentIDInput struct {
	DepartmentID string `path:"departmentId" format:"uuid"`
}

type RenameDepartmentInput struct {
	DepartmentID string `path:"departmentId" format:"uuid"`
	Body         struct {
		Version int     `json:"version" minimum:"1" doc:"The version you last read"`
		NameEN  *string `json:"nameEn,omitempty" minLength:"1" maxLength:"200"`
		NameFR  *string `json:"nameFr,omitempty" minLength:"1" maxLength:"200"`
	}
}

type ArchiveDepartmentInput struct {
	DepartmentID string `path:"departmentId" format:"uuid"`
	Body         struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	}
}

// ---------- operations ----------

// RegisterDepartments adds the department operations (M01 structure) to api.
func RegisterDepartments(api huma.API, units *orgunit.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "createDepartment", Method: http.MethodPost, Path: "/v1/departments", Tags: []string{tagDepartments},
		Summary:       "Create a department under an existing faculty or school (registrar)",
		Description:   "The department starts active: no approval is needed under an existing faculty.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *CreateDepartmentInput) (*CreateDepartmentOutput, error) {
		b := in.Body
		u, err := units.CreateDepartment(ctx, uuid.MustParse(b.FacultyID), b.Code, b.NameEN, b.NameFR)
		if err != nil {
			return nil, err
		}
		return &CreateDepartmentOutput{Location: "/v1/departments/" + u.ID.String(), Body: toDepartment(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listDepartments", Method: http.MethodGet, Path: "/v1/departments", Tags: []string{tagDepartments},
		Summary: "Browse departments (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListDepartmentsInput) (*ListDepartmentsOutput, error) {
		f := orgunit.Filter{Query: in.Q}
		if in.FacultyID != "" {
			id := uuid.MustParse(in.FacultyID)
			f.ParentID = &id
		}
		if in.Status != "" {
			s := orgunit.Status(in.Status)
			f.Status = &s
		}
		if in.After != "" {
			f.After = &in.After
		}
		p, err := units.ListDepartments(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := DepartmentPage{Items: make([]Department, 0, len(p.Items))}
		for _, u := range p.Items {
			out.Items = append(out.Items, toDepartment(ctx, u))
		}
		if p.NextAfter != nil {
			out.NextAfter = *p.NextAfter
		}
		return &ListDepartmentsOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getDepartment", Method: http.MethodGet, Path: "/v1/departments/{departmentId}", Tags: []string{tagDepartments},
		Summary: "Get one department (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *DepartmentIDInput) (*DepartmentOutput, error) {
		u, err := units.GetDepartment(ctx, uuid.MustParse(in.DepartmentID))
		if err != nil {
			return nil, err
		}
		return &DepartmentOutput{Body: toDepartment(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "renameDepartment", Method: http.MethodPatch, Path: "/v1/departments/{departmentId}", Tags: []string{tagDepartments},
		Summary: "Rename an active department; documents already issued keep the old name",
		Description: "The code can't change. Moving a department to another faculty is a dated change approved by the VC " +
			"(BR-FND-003) and is not part of this endpoint.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *RenameDepartmentInput) (*DepartmentOutput, error) {
		u, err := units.RenameDepartment(ctx, uuid.MustParse(in.DepartmentID), in.Body.Version, in.Body.NameEN, in.Body.NameFR)
		if err != nil {
			return nil, err
		}
		return &DepartmentOutput{Body: toDepartment(ctx, u)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "archiveDepartment", Method: http.MethodPost, Path: "/v1/departments/{departmentId}/archive", Tags: []string{tagDepartments},
		Summary: "Archive a department that owns no active courses",
		Description: "Units are archived, never deleted: students, results and documents keep pointing at them. " +
			"`orgunit.in_use` (409) carries `params.activeCourses`.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *ArchiveDepartmentInput) (*DepartmentOutput, error) {
		u, err := units.ArchiveDepartment(ctx, uuid.MustParse(in.DepartmentID), in.Body.Version, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		return &DepartmentOutput{Body: toDepartment(ctx, u)}, nil
	})
}

func toDepartment(ctx context.Context, u orgunit.Unit) Department {
	d := Department{
		ID: u.ID.String(), Code: u.Code, Name: u.Name(i18n.LocaleFrom(ctx)), NameEN: u.NameEN, NameFR: u.NameFR,
		Status: string(u.Status), Version: u.Version, CreatedAt: u.CreatedAt.UTC(), UpdatedAt: u.UpdatedAt.UTC(),
		ArchivedAt: utc(u.ArchivedAt),
	}
	if u.ParentID != nil {
		d.FacultyID = u.ParentID.String()
	}
	return d
}
