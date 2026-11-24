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
	Name string `json:"name" enum:"active_faculty,active_department,academic_year_published,academic_rules" doc:"active_faculty: at least one active faculty or school; active_department: at least one active department; academic_year_published: a published academic calendar; academic_rules: university-wide academic rules approved (A-08)"`
	OK   bool   `json:"ok"`
}

type InstitutionContact struct {
	Address string `json:"address" example:"P.O. Box 39, Bambili"`
	Phone   string `json:"phone" example:"+237 222 00 00 00"`
	Email   string `json:"email" example:"registrar@uniba.cm"`
	Website string `json:"website" example:"https://uniba.cm"`
}

type Institution struct {
	ID              string             `json:"id" format:"uuid"`
	Slug            string             `json:"slug" example:"uba"`
	Kind            string             `json:"kind" enum:"university,affiliated_institute"`
	Name            string             `json:"name" doc:"In the caller's language"`
	NameEN          string             `json:"nameEn"`
	NameFR          string             `json:"nameFr"`
	ShortNameEN     string             `json:"shortNameEn" example:"UBa"`
	ShortNameFR     string             `json:"shortNameFr" example:"UBa"`
	Acronym         string             `json:"acronym" example:"UBA"`
	Contact         InstitutionContact `json:"contact"`
	BrandColour     string             `json:"brandColour" example:"#1f4e79" doc:"#rrggbb, or empty"`
	Status          string             `json:"status" enum:"onboarding,active,suspended,offboarded"`
	Locale          string             `json:"defaultLocale" enum:"en,fr"`
	TimeZone        string             `json:"timeZone" example:"Africa/Douala"`
	Currency        string             `json:"currency" enum:"XAF"`
	MatriculeFormat string             `json:"matriculeFormat" example:"{YY}{FAC}{SEQ:4}" doc:"Empty until set"`
	Motto           string             `json:"motto" example:"Knowledge for service"`
	Country         string             `json:"country" example:"CM" doc:"ISO 3166-1 alpha-2, or empty"`
	Region          string             `json:"region" example:"North-West"`
	MatriculeLocked bool               `json:"matriculeFormatLocked" doc:"Students already hold matricules in this format, so it can't change (BR-FND-007)"`
	Version         int                `json:"version" doc:"Send this back when editing; 0 until the profile is first edited"`
	UpdatedAt       *time.Time         `json:"updatedAt,omitempty"`
	CreatedAt       time.Time          `json:"createdAt"`
	Ready           bool               `json:"ready" doc:"Every readiness check passed. Only meaningful while onboarding"`
	Checks          []ReadinessCheck   `json:"checks" doc:"The go-live checklist, while onboarding. The go-live response lists the checks that passed; afterwards it is empty"`
}

type UpdateInstitutionInput struct {
	Body struct {
		Version int `json:"version" minimum:"0" doc:"The version you last read"`
		// Registrar
		NameEN          *string `json:"nameEn,omitempty" maxLength:"200"`
		NameFR          *string `json:"nameFr,omitempty" maxLength:"200"`
		ShortNameEN     *string `json:"shortNameEn,omitempty" maxLength:"50"`
		ShortNameFR     *string `json:"shortNameFr,omitempty" maxLength:"50"`
		Acronym         *string `json:"acronym,omitempty" maxLength:"10" doc:"2 to 10 letters or digits; upper-cased; empty clears it"`
		Address         *string `json:"address,omitempty" maxLength:"500"`
		Phone           *string `json:"phone,omitempty" maxLength:"20"`
		Email           *string `json:"email,omitempty" maxLength:"254"`
		Website         *string `json:"website,omitempty" maxLength:"200"`
		BrandColour     *string `json:"brandColour,omitempty" maxLength:"7" doc:"#rrggbb; empty clears it"`
		MatriculeFormat *string `json:"matriculeFormat,omitempty" maxLength:"40" example:"{YY}{FAC}{SEQ:4}"`
		Motto           *string `json:"motto,omitempty" maxLength:"200"`
		Country         *string `json:"country,omitempty" maxLength:"2" doc:"Two letters, e.g. CM; empty clears it"`
		Region          *string `json:"region,omitempty" maxLength:"100"`
		// System administrator
		Locale   *string `json:"defaultLocale,omitempty" enum:"en,fr"`
		TimeZone *string `json:"timeZone,omitempty" maxLength:"64" example:"Africa/Douala"`
		Currency *string `json:"currency,omitempty" enum:"XAF"`
	}
}

type PreviewMatriculeInput struct {
	Format    string `query:"format" required:"true" maxLength:"40" example:"{YY}{FAC}{SEQ:4}"`
	Faculty   string `query:"faculty" maxLength:"8" doc:"Faculty or school code to show; default SC"`
	Programme string `query:"programme" maxLength:"40" doc:"Programme code to show; default BSC-CSC"`
}

type MatriculePreview struct {
	Format  string   `json:"format" doc:"The format as it would be saved (normalised)"`
	Samples []string `json:"samples" example:"[\"26SC0001\",\"26SC0002\",\"26SC0412\"]" doc:"The 1st, 2nd and 412th student of the faculty entering this year"`
}

type MatriculePreviewOutput struct{ Body MatriculePreview }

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
		OperationID: "updateInstitution", Method: http.MethodPatch, Path: "/v1/institution", Tags: []string{tagInstitution},
		Summary: "Edit the institution's profile (registrar) or technical settings (system administrator)",
		Description: "Partial: only the fields sent change; an empty string clears an optional field. " +
			"Names, short names, acronym, contact, motto, country, region, brand colour and matricule format need the " +
			"registrar (`institution.profile.manage`), or, while the institution is still onboarding, the system " +
			"administrator (the set-up wizard); default language, time zone and currency need the system administrator " +
			"(`institution.settings.manage`); an edit touching both needs both. " +
			"`institution.matricule_format_invalid` (422): `params.rule` says what is wrong (e.g. `seq_missing`, " +
			"`faculty_missing`, `unknown_token` with `params.token`). `institution.matricule_format_locked` (409): " +
			"students already hold matricules in the current format (BR-FND-007). A stale `version` → 409 " +
			"`conflict.stale_version`. Logo and signatories are not editable yet.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *UpdateInstitutionInput) (*InstitutionOutput, error) {
		b := in.Body
		v, err := svc.Update(ctx, b.Version, institution.Changes{
			NameEN: b.NameEN, NameFR: b.NameFR, ShortNameEN: b.ShortNameEN, ShortNameFR: b.ShortNameFR,
			Acronym: b.Acronym, Address: b.Address, Phone: b.Phone, Email: b.Email, Website: b.Website,
			BrandColour: b.BrandColour, MatriculeFormat: b.MatriculeFormat, Motto: b.Motto, Country: b.Country, Region: b.Region,
			Locale: b.Locale, TimeZone: b.TimeZone, Currency: b.Currency,
		})
		if err != nil {
			return nil, err
		}
		return &InstitutionOutput{Body: toInstitution(ctx, v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "previewMatriculeFormat", Method: http.MethodGet, Path: "/v1/institution/matricule-format/preview",
		Tags:    []string{tagInstitution},
		Summary: "See sample matricules for a format before saving it (anyone signed in)",
		Description: "Tokens: `{YY}`, `{YYYY}`, `{FAC}`, `{PROG}`, `{SEQ:n}` (n = 3 to 8 digits); other characters " +
			"A–Z, 0–9, `-`, `/`, `.`. A format needs one year token, `{FAC}` and one `{SEQ:n}`. Same 422 " +
			"`institution.matricule_format_invalid` as saving. Nothing is saved.",
		Errors: []int{http.StatusUnauthorized, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *PreviewMatriculeInput) (*MatriculePreviewOutput, error) {
		f, samples, err := svc.PreviewMatricule(ctx, in.Format, in.Faculty, in.Programme)
		if err != nil {
			return nil, err
		}
		return &MatriculePreviewOutput{Body: MatriculePreview{Format: f, Samples: samples}}, nil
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
		NameFR: p.NameFR, ShortNameEN: p.ShortNameEN, ShortNameFR: p.ShortNameFR, Acronym: p.Acronym,
		Contact: InstitutionContact{Address: p.Contact.Address, Phone: p.Contact.Phone, Email: p.Contact.Email,
			Website: p.Contact.Website},
		BrandColour: p.BrandColour, Status: string(p.Status), Locale: p.Locale, TimeZone: p.TimeZone,
		Currency: p.Currency, MatriculeFormat: p.MatriculeFormat, MatriculeLocked: v.MatriculeLocked, Version: p.Version,
		Motto: p.Motto, Country: p.Country, Region: p.Region,
		CreatedAt: p.CreatedAt.UTC(), Ready: institution.Ready(v.Checks), Checks: make([]ReadinessCheck, 0, len(v.Checks)),
	}
	if p.UpdatedAt != nil {
		t := p.UpdatedAt.UTC()
		out.UpdatedAt = &t
	}
	for _, c := range v.Checks {
		out.Checks = append(out.Checks, ReadinessCheck{Name: c.Name, OK: c.OK})
	}
	return out
}
