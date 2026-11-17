package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/foundation/me"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// ---------- wire types ----------

type MeUnit struct {
	ID   string `json:"id" format:"uuid"`
	Type string `json:"type" enum:"faculty,school,department,centre"`
	Code string `json:"code" example:"CSC"`
	Name string `json:"name" doc:"In the caller's language"`
}

type MeRole struct {
	AssignmentID string     `json:"assignmentId" format:"uuid"`
	Role         string     `json:"role" example:"hod"`
	RoleName     string     `json:"roleName" doc:"In the caller's language"`
	Scope        string     `json:"scope" enum:"institution,faculty,department,level,course,offering,relationship,session,office,hall,clinic,self" doc:"self: a role that comes from a record, e.g. student"`
	Unit         *MeUnit    `json:"unit,omitempty" doc:"The unit the role is over; absent for institution-wide roles"`
	ValidFrom    time.Time  `json:"validFrom"`
	ValidTo      *time.Time `json:"validTo,omitempty"`
	Acting       bool       `json:"acting" doc:"Standing in for someone, until validTo"`
}

type MeStaff struct {
	StaffNumber string `json:"staffNumber" example:"UBA/0007"`
	Contract    string `json:"contract" enum:"permanent,part_time,visiting"`
	Email       string `json:"email"`
}

type MeStudent struct {
	ID          string `json:"id" format:"uuid"`
	Matricule   string `json:"matricule" example:"24SC0001"`
	Status      string `json:"status"`
	Level       int    `json:"level" example:"200"`
	ProgrammeID string `json:"programmeId" format:"uuid"`
	FacultyID   string `json:"facultyId" format:"uuid"`
}

type MeInstitution struct {
	Slug     string `json:"slug" example:"uba"`
	Status   string `json:"status" enum:"onboarding,active,suspended,offboarded"`
	Locale   string `json:"defaultLocale" enum:"en,fr"`
	TimeZone string `json:"timeZone" example:"Africa/Douala"`
}

type MeOutput struct {
	Body struct {
		UserID      string        `json:"userId" format:"uuid"`
		PersonID    string        `json:"personId" format:"uuid"`
		GivenNames  string        `json:"givenNames"`
		FamilyName  string        `json:"familyName"`
		DisplayName string        `json:"displayName" example:"Samuel Tanyi"`
		Locale      string        `json:"locale" enum:"en,fr" doc:"The user's preferred language, else the institution's default: the language to start the app in. Names in this response follow Accept-Language, as everywhere"`
		Institution MeInstitution `json:"institution"`
		Roles       []MeRole      `json:"roles" doc:"Roles held today, for the active-role switcher, appointed ones (hod over CSC) and those from a record (student)"`
		Staff       *MeStaff      `json:"staff,omitempty" doc:"Present for staff members"`
		Student     *MeStudent    `json:"student,omitempty" doc:"Present for students"`
		Modules     []string      `json:"modules" doc:"Modules switched on for the institution, core included: build the menu from these" example:"[\"M01\",\"M02\",\"M03\",\"M04\",\"M17\",\"M30\"]"`
	}
}

type UpdateMeInput struct {
	Body struct {
		Locale *string `json:"locale" enum:"en,fr" nullable:"true" doc:"en, fr, or null for the institution's default"`
	}
}

// ---------- operations ----------

// RegisterMe adds GET /v1/me to api.
func RegisterMe(api huma.API, svc *me.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "getMe", Method: http.MethodGet, Path: "/v1/me", Tags: []string{tagMe},
		Summary: "Who am I here: account, roles held today, staff or student record, modules switched on",
		Description: "Call once after sign-in. Sign-in and sign-out themselves happen at the identity provider " +
			"(the institution's Keycloak realm); this API only checks the bearer token. A suspended or deactivated " +
			"account gets 403 `identity.account_disabled`.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		m, err := svc.Get(ctx)
		if err != nil {
			return nil, err
		}
		return toMe(ctx, m), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateMe", Method: http.MethodPatch, Path: "/v1/me", Tags: []string{tagMe},
		Summary: "Set my preferred language (anyone signed in)",
		Description: "`locale` is `en`, `fr`, or `null` to go back to the institution's default. Returns the same view as " +
			"GET /v1/me. Saving the language already set changes nothing. The preference is kept here; the sign-in " +
			"pages and emails at the identity provider keep their own language setting for now.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, in *UpdateMeInput) (*MeOutput, error) {
		locale := ""
		if in.Body.Locale != nil {
			locale = *in.Body.Locale
		}
		m, err := svc.SetLocale(ctx, locale)
		if err != nil {
			return nil, err
		}
		return toMe(ctx, m), nil
	})
}

func toMe(ctx context.Context, m me.Me) *MeOutput {
	t, _ := tenancy.From(ctx)
	locale := m.Locale
	if locale == "" {
		locale = t.Locale
	}
	if locale == "" {
		locale = "en"
	}
	o := &MeOutput{}
	b := &o.Body
	b.UserID, b.PersonID = m.UserID.String(), m.PersonID.String()
	b.GivenNames, b.FamilyName, b.DisplayName = m.GivenNames, m.FamilyName, m.GivenNames+" "+m.FamilyName
	b.Locale = locale
	names := i18n.LocaleFrom(ctx) // names follow the request's language, like every endpoint
	b.Institution = MeInstitution{Slug: t.Slug, Status: string(t.Status), Locale: t.Locale}
	if t.TimeZone != nil {
		b.Institution.TimeZone = t.TimeZone.String()
	}
	b.Roles = make([]MeRole, 0, len(m.Roles))
	for _, r := range m.Roles {
		mr := MeRole{AssignmentID: r.AssignmentID.String(), Role: r.Role, RoleName: i18n.T(names, "role.name."+r.Role),
			Scope: r.Scope, ValidFrom: r.ValidFrom.UTC(), ValidTo: utc(r.ValidTo), Acting: r.Acting}
		if r.Unit != nil && r.Unit.Code != "" {
			name := r.Unit.NameEN
			if names == "fr" {
				name = r.Unit.NameFR
			}
			mr.Unit = &MeUnit{ID: r.Unit.ID.String(), Type: r.Unit.Type, Code: r.Unit.Code, Name: name}
		}
		b.Roles = append(b.Roles, mr)
	}
	if m.Staff != nil {
		b.Staff = &MeStaff{StaffNumber: m.Staff.StaffNumber, Contract: m.Staff.Contract, Email: m.Staff.Email}
	}
	if s := m.Student; s != nil {
		b.Student = &MeStudent{ID: s.ID.String(), Matricule: s.Matricule, Status: s.Status, Level: s.Level,
			ProgrammeID: s.ProgrammeID.String(), FacultyID: s.FacultyID.String()}
	}
	b.Modules = m.Modules
	if b.Modules == nil {
		b.Modules = []string{}
	}
	return o
}
