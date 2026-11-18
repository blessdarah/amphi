package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type Campus struct {
	ID         string     `json:"id" format:"uuid"`
	Code       string     `json:"code" example:"BAMBILI"`
	Name       string     `json:"name" doc:"In the caller's language"`
	NameEN     string     `json:"nameEn" example:"Bambili campus"`
	NameFR     string     `json:"nameFr" example:"Campus de Bambili"`
	Town       string     `json:"town" example:"Bambili"`
	TimeZone   string     `json:"timeZone" example:"Africa/Douala"`
	Status     string     `json:"status" enum:"active,archived"`
	Units      int        `json:"units" doc:"Faculties, schools and departments on this campus"`
	IsMain     bool       `json:"isMain" doc:"The main campus: its address prints on official documents. One per institution; the first campus created"`
	Version    int        `json:"version"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
}

type CampusOutput struct{ Body Campus }

type CreateCampusInput struct {
	Body struct {
		Code     string `json:"code" minLength:"2" maxLength:"10" example:"BAMBILI" doc:"2 to 10 letters or digits, starting with a letter; stored in capitals"`
		NameEN   string `json:"nameEn" minLength:"1" maxLength:"200" example:"Bambili campus"`
		NameFR   string `json:"nameFr" minLength:"1" maxLength:"200" example:"Campus de Bambili"`
		Town     string `json:"town" minLength:"1" maxLength:"100" example:"Bambili"`
		TimeZone string `json:"timeZone,omitempty" maxLength:"64" example:"Africa/Douala" doc:"IANA time zone. Default: the institution's"`
	}
}

type CreateCampusOutput struct {
	Location string `header:"Location"`
	Body     Campus
}

type ListCampusesInput struct {
	Status string `query:"status" enum:"active,archived" doc:"Default: all"`
}

type ListCampusesOutput struct {
	Body struct {
		Items []Campus `json:"items"`
	}
}

type CampusIDInput struct {
	CampusID string `path:"campusId" format:"uuid"`
}

type EditCampusInput struct {
	CampusID string `path:"campusId" format:"uuid"`
	Body     struct {
		Version  int     `json:"version" minimum:"1"`
		NameEN   *string `json:"nameEn,omitempty" maxLength:"200"`
		NameFR   *string `json:"nameFr,omitempty" maxLength:"200"`
		Town     *string `json:"town,omitempty" maxLength:"100"`
		TimeZone *string `json:"timeZone,omitempty" maxLength:"64"`
	}
}

type ArchiveCampusInput struct {
	CampusID string `path:"campusId" format:"uuid"`
	Body     struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason,omitempty" maxLength:"500"`
	}
}

type ReactivateCampusInput struct {
	CampusID string `path:"campusId" format:"uuid"`
	Body     struct {
		Version int `json:"version" minimum:"1"`
	}
}

type UnitIDInput struct {
	UnitID string `path:"unitId" format:"uuid" doc:"A faculty, school or department id"`
}

type SetUnitCampusesInput struct {
	UnitID string `path:"unitId" format:"uuid" doc:"A faculty, school or department id"`
	Body   struct {
		CampusIDs []string `json:"campusIds" maxItems:"20" doc:"The whole list: it replaces the current one. Empty takes the unit off every campus"`
	}
}

type UnitCampusesOutput struct {
	Body struct {
		UnitID   string   `json:"unitId" format:"uuid"`
		Campuses []Campus `json:"campuses"`
	}
}

// ---------- operations ----------

// RegisterCampuses adds campuses and a unit's campuses (M01 A, A-01 step 2) to api.
func RegisterCampuses(api huma.API, svc *campus.Service) {
	out := func(ctx context.Context, c campus.Campus) Campus { return toCampus(i18n.LocaleFrom(ctx), c) }
	one := func(ctx context.Context, c campus.Campus, err error) (*CampusOutput, error) {
		if err != nil {
			return nil, err
		}
		return &CampusOutput{Body: out(ctx, c)}, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "createCampus", Method: http.MethodPost, Path: "/v1/campuses", Tags: []string{tagCampuses},
		Summary: "Create a campus (system administrator)", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *CreateCampusInput) (*CreateCampusOutput, error) {
		b := in.Body
		c, err := svc.Create(ctx, b.Code, campus.Input{NameEN: b.NameEN, NameFR: b.NameFR, Town: b.Town, TimeZone: b.TimeZone})
		if err != nil {
			return nil, err
		}
		return &CreateCampusOutput{Location: "/v1/campuses/" + c.ID.String(), Body: out(ctx, c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listCampuses", Method: http.MethodGet, Path: "/v1/campuses", Tags: []string{tagCampuses},
		Summary: "List campuses by code (anyone signed in)", Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListCampusesInput) (*ListCampusesOutput, error) {
		var st *campus.Status
		if in.Status != "" {
			s := campus.Status(in.Status)
			st = &s
		}
		cs, err := svc.List(ctx, st)
		if err != nil {
			return nil, err
		}
		o := &ListCampusesOutput{}
		o.Body.Items = make([]Campus, 0, len(cs))
		for _, c := range cs {
			o.Body.Items = append(o.Body.Items, out(ctx, c))
		}
		return o, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getCampus", Method: http.MethodGet, Path: "/v1/campuses/{campusId}", Tags: []string{tagCampuses},
		Summary: "Get a campus (anyone signed in)", Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *CampusIDInput) (*CampusOutput, error) {
		c, err := svc.Get(ctx, uuid.MustParse(in.CampusID))
		return one(ctx, c, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateCampus", Method: http.MethodPatch, Path: "/v1/campuses/{campusId}", Tags: []string{tagCampuses},
		Summary: "Change a campus's names, town or time zone (system administrator)",
		Description: "The code can't change. An archived campus is read-only (`campus.wrong_status`). An edit that " +
			"changes nothing returns the campus as it is, with the same version.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *EditCampusInput) (*CampusOutput, error) {
		b := in.Body
		c, err := svc.Edit(ctx, uuid.MustParse(in.CampusID), b.Version, b.NameEN, b.NameFR, b.Town, b.TimeZone)
		return one(ctx, c, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "archiveCampus", Method: http.MethodPost, Path: "/v1/campuses/{campusId}/archive", Tags: []string{tagCampuses},
		Summary:     "Archive a campus with no units on it (system administrator)",
		Description: "Refused while faculties, schools or departments are on it (`campus.in_use`, with `params.units`). The code stays reserved.",
		Errors:      manageErrors,
	}, func(ctx context.Context, in *ArchiveCampusInput) (*CampusOutput, error) {
		c, err := svc.Archive(ctx, uuid.MustParse(in.CampusID), in.Body.Version, in.Body.Reason)
		return one(ctx, c, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "reactivateCampus", Method: http.MethodPost, Path: "/v1/campuses/{campusId}/reactivate", Tags: []string{tagCampuses},
		Summary: "Bring an archived campus back (system administrator)", Errors: manageErrors,
	}, func(ctx context.Context, in *ReactivateCampusInput) (*CampusOutput, error) {
		c, err := svc.Reactivate(ctx, uuid.MustParse(in.CampusID), in.Body.Version)
		return one(ctx, c, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "makeMainCampus", Method: http.MethodPost, Path: "/v1/campuses/{campusId}/make-main", Tags: []string{tagCampuses},
		Summary:     "Make this campus the main one (system administrator)",
		Description: "The campus that was main stops being main. Only an active campus can be main; the main campus can't be archived (`campus.is_main`).",
		Errors:      manageErrors,
	}, func(ctx context.Context, in *ReactivateCampusInput) (*CampusOutput, error) {
		c, err := svc.MakeMain(ctx, uuid.MustParse(in.CampusID), in.Body.Version)
		return one(ctx, c, err)
	})

	unitOut := func(ctx context.Context, unit string, cs []campus.Campus, err error) (*UnitCampusesOutput, error) {
		if err != nil {
			return nil, err
		}
		o := &UnitCampusesOutput{}
		o.Body.UnitID = unit
		o.Body.Campuses = make([]Campus, 0, len(cs))
		for _, c := range cs {
			o.Body.Campuses = append(o.Body.Campuses, out(ctx, c))
		}
		return o, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "getUnitCampuses", Method: http.MethodGet, Path: "/v1/org-units/{unitId}/campuses", Tags: []string{tagCampuses},
		Summary: "The campuses a faculty, school or department is on (anyone signed in)", Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *UnitIDInput) (*UnitCampusesOutput, error) {
		cs, err := svc.UnitCampuses(ctx, uuid.MustParse(in.UnitID))
		return unitOut(ctx, in.UnitID, cs, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "setUnitCampuses", Method: http.MethodPut, Path: "/v1/org-units/{unitId}/campuses", Tags: []string{tagCampuses},
		Summary: "Set the campuses an active faculty, school or department is on (registrar)",
		Description: "Replaces the whole list. Each campus must be active (`campus.not_active`), unless the unit is " +
			"already on it. `campus.unknown_unit` (404): no active unit has this id.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *SetUnitCampusesInput) (*UnitCampusesOutput, error) {
		ids := make([]uuid.UUID, 0, len(in.Body.CampusIDs))
		for _, s := range in.Body.CampusIDs {
			id, err := uuid.Parse(s)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("campusIds must be uuids")
			}
			ids = append(ids, id)
		}
		cs, err := svc.SetUnitCampuses(ctx, uuid.MustParse(in.UnitID), ids)
		return unitOut(ctx, in.UnitID, cs, err)
	})
}

func toCampus(locale string, c campus.Campus) Campus {
	return Campus{ID: c.ID.String(), Code: c.Code, Name: c.Name(locale), NameEN: c.NameEN, NameFR: c.NameFR, Town: c.Town,
		TimeZone: c.TimeZone, Status: string(c.Status), Units: c.Units, IsMain: c.IsMain, Version: c.Version,
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(), ArchivedAt: utc(c.ArchivedAt)}
}
