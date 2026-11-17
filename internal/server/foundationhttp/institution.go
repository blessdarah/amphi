package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/foundation/institution"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type ReadinessCheck struct {
	Name string `json:"name" enum:"active_faculty,active_department" doc:"active_faculty: at least one active faculty or school; active_department: at least one active department"`
	OK   bool   `json:"ok"`
}

type Institution struct {
	ID        string           `json:"id" format:"uuid"`
	Slug      string           `json:"slug" example:"uba"`
	Kind      string           `json:"kind" enum:"university,affiliated_institute"`
	Name      string           `json:"name" doc:"In the caller's language"`
	NameEN    string           `json:"nameEn"`
	NameFR    string           `json:"nameFr"`
	Status    string           `json:"status" enum:"onboarding,active,suspended,offboarded"`
	Locale    string           `json:"defaultLocale" enum:"en,fr"`
	TimeZone  string           `json:"timeZone" example:"Africa/Douala"`
	CreatedAt time.Time        `json:"createdAt"`
	Ready     bool             `json:"ready" doc:"Every readiness check passed. Only meaningful while onboarding"`
	Checks    []ReadinessCheck `json:"checks" doc:"The go-live checklist, while onboarding. The go-live response lists the checks that passed; afterwards it is empty"`
}

type InstitutionOutput struct{ Body Institution }

type GoLiveInput struct {
	Body *struct {
		Reason string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	} `required:"false"`
}

// ---------- operations ----------

// RegisterInstitution adds the institution profile operations (M01 part A) to api.
func RegisterInstitution(api huma.API, svc *institution.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "getInstitution", Method: http.MethodGet, Path: "/v1/institution", Tags: []string{tagInstitution},
		Summary: "Get the institution's profile and go-live checklist (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*InstitutionOutput, error) {
		v, err := svc.Get(ctx)
		if err != nil {
			return nil, err
		}
		return &InstitutionOutput{Body: toInstitution(ctx, v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "goLiveInstitution", Method: http.MethodPost, Path: "/v1/institution/go-live", Tags: []string{tagInstitution},
		Summary: "Take the institution live once set-up is done (registrar); one way",
		Description: "Moves the institution from `onboarding` to `active`. From then on new faculties and schools " +
			"are proposals for the VC. `institution.not_onboarding` (409): it is not onboarding (already live, " +
			"suspended or offboarded). `institution.not_ready` (409): `params.failed` lists the readiness checks " +
			"that failed. Other servers may keep applying the old status for up to a minute.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *GoLiveInput) (*InstitutionOutput, error) {
		reason := ""
		if in.Body != nil {
			reason = in.Body.Reason
		}
		v, err := svc.GoLive(ctx, reason)
		if err != nil {
			return nil, err
		}
		return &InstitutionOutput{Body: toInstitution(ctx, v)}, nil
	})
}

func toInstitution(ctx context.Context, v institution.View) Institution {
	p := v.Profile
	out := Institution{
		ID: p.ID.String(), Slug: p.Slug, Kind: p.Kind, Name: p.Name(i18n.LocaleFrom(ctx)), NameEN: p.NameEN,
		NameFR: p.NameFR, Status: string(p.Status), Locale: p.Locale, TimeZone: p.TimeZone,
		CreatedAt: p.CreatedAt.UTC(), Ready: institution.Ready(v.Checks), Checks: make([]ReadinessCheck, 0, len(v.Checks)),
	}
	for _, c := range v.Checks {
		out.Checks = append(out.Checks, ReadinessCheck{Name: c.Name, OK: c.OK})
	}
	return out
}
