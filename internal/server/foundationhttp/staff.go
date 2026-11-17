package foundationhttp

import (
	"context"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/staff"
)

// ---------- wire types ----------

type StaffMember struct {
	UserID          string     `json:"userId" format:"uuid" doc:"The account; use it to give the person roles (POST /v1/role-assignments)"`
	PersonID        string     `json:"personId" format:"uuid"`
	GivenNames      string     `json:"givenNames"`
	FamilyName      string     `json:"familyName"`
	StaffNumber     string     `json:"staffNumber" example:"UBA/2026/0142"`
	Contract        string     `json:"contract" enum:"permanent,part_time,visiting"`
	Email           string     `json:"email" format:"email"`
	Phone           string     `json:"phone,omitempty"`
	Locale          string     `json:"locale,omitempty" enum:"en,fr" doc:"Absent: the institution's default language"`
	Status          string     `json:"status" enum:"invited,active,suspended,deactivated"`
	InviteExpired   bool       `json:"inviteExpired" doc:"Invited and the link has run out: resend it"`
	InvitedAt       *time.Time `json:"invitedAt,omitempty"`
	InviteExpiresAt *time.Time `json:"inviteExpiresAt,omitempty"`
	ActivatedAt     *time.Time `json:"activatedAt,omitempty" doc:"First sign-in"`
	DeactivatedAt   *time.Time `json:"deactivatedAt,omitempty"`
	Version         int        `json:"version" doc:"Send this back when you change the account"`
	CreatedAt       time.Time  `json:"createdAt"`
}

type StaffOutput struct{ Body StaffMember }

type InviteStaffInput struct {
	Body struct {
		GivenNames  string `json:"givenNames" minLength:"1" maxLength:"100" example:"Grace"`
		FamilyName  string `json:"familyName" minLength:"1" maxLength:"100" example:"Mbuh"`
		Email       string `json:"email" format:"email" maxLength:"254" doc:"The invite goes here; it is also the login"`
		Phone       string `json:"phone,omitempty" maxLength:"20" example:"+237677123456"`
		StaffNumber string `json:"staffNumber" minLength:"2" maxLength:"20" example:"UBA/2026/0142" doc:"Unique in the institution; upper-cased"`
		Contract    string `json:"contract" enum:"permanent,part_time,visiting"`
		Locale      string `json:"locale,omitempty" enum:"en,fr"`
	}
}

type InviteStaffOutput struct {
	Location string `header:"Location"`
	Body     struct {
		StaffMember
		InviteSent bool `json:"inviteSent" doc:"False when the invite email couldn't be sent: the account exists, resend the invite"`
	}
}

type ListStaffInput struct {
	Status   string `query:"status" enum:"invited,active,suspended,deactivated" doc:"Default: all"`
	Contract string `query:"contract" enum:"permanent,part_time,visiting"`
	Q        string `query:"q" maxLength:"100" doc:"Part of a name or email, or the start of a staff number"`
	Limit    int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After    string `query:"after" maxLength:"300" doc:"next from the previous page"`
}

type StaffPage struct {
	Items []StaffMember `json:"items"`
	Next  string        `json:"next,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListStaffOutput struct{ Body StaffPage }

type StaffIDInput struct {
	UserID string `path:"userId" format:"uuid"`
}

type UpdateStaffInput struct {
	UserID string `path:"userId" format:"uuid"`
	Body   struct {
		Version     int     `json:"version" minimum:"1" doc:"The version you last read"`
		GivenNames  *string `json:"givenNames,omitempty" minLength:"1" maxLength:"100"`
		FamilyName  *string `json:"familyName,omitempty" minLength:"1" maxLength:"100"`
		Email       *string `json:"email,omitempty" format:"email" maxLength:"254" doc:"Also changes the login"`
		Phone       *string `json:"phone,omitempty" maxLength:"20" doc:"\"\" removes it"`
		StaffNumber *string `json:"staffNumber,omitempty" minLength:"2" maxLength:"20"`
		Contract    *string `json:"contract,omitempty" enum:"permanent,part_time,visiting"`
		Locale      *string `json:"locale,omitempty" enum:"en,fr,"`
	}
}

type StaffVersionInput struct {
	UserID string `path:"userId" format:"uuid"`
	Body   struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	}
}

type DeactivateStaffOutput struct {
	Body struct {
		StaffMember
		RolesEnded int `json:"rolesEnded" doc:"Role assignments ended with the account"`
	}
}

// ---------- operations ----------

// RegisterStaff adds the staff account operations (M04, A-04) to api.
func RegisterStaff(api huma.API, svc *staff.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "inviteStaff", Method: http.MethodPost, Path: "/v1/staff", Tags: []string{tagStaff},
		Summary: "Invite a staff member (system administrator)",
		Description: "Creates the person, their account and their login at the sign-in service, then emails an invite link that " +
			"works for 7 days. The account is `invited` until the person signs in for the first time. Give them roles with " +
			"POST /v1/role-assignments straight away (using `userId`). `staff.login_taken` (409) means the sign-in service " +
			"already has a login with that email; `staff.identity_provider_unavailable` (502) means it didn't answer and " +
			"nothing was created.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict, http.StatusBadGateway},
	}, func(ctx context.Context, in *InviteStaffInput) (*InviteStaffOutput, error) {
		b := in.Body
		res, err := svc.Invite(ctx, staff.Details{GivenNames: b.GivenNames, FamilyName: b.FamilyName, StaffNumber: b.StaffNumber,
			Contract: staff.Contract(b.Contract), Email: b.Email, Phone: b.Phone, Locale: b.Locale})
		if err != nil {
			return nil, err
		}
		out := &InviteStaffOutput{Location: "/v1/staff/" + res.Member.UserID.String()}
		out.Body.StaffMember, out.Body.InviteSent = toStaff(res.Member), res.InviteSent
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listStaff", Method: http.MethodGet, Path: "/v1/staff", Tags: []string{tagStaff},
		Summary:     "Find staff by status, contract or name (system administrator, registrar, VC, Director of HR)",
		Description: "Ordered by family name. Pending invites: `?status=invited` (each says whether its link has expired).",
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, in *ListStaffInput) (*ListStaffOutput, error) {
		f := staff.Filter{Status: staff.Status(in.Status), Contract: staff.Contract(in.Contract), Query: in.Q}
		if in.After != "" {
			after, ok := decodeStaffCursor(in.After)
			if !ok {
				return nil, huma.Error422UnprocessableEntity("invalid cursor", &huma.ErrorDetail{Location: "query.after", Message: "not a cursor from a previous page"})
			}
			f.After = &after
		}
		p, err := svc.List(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := StaffPage{Items: make([]StaffMember, 0, len(p.Items))}
		for _, m := range p.Items {
			out.Items = append(out.Items, toStaff(m))
		}
		if p.Next != nil {
			out.Next = encodeStaffCursor(*p.Next)
		}
		return &ListStaffOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getStaff", Method: http.MethodGet, Path: "/v1/staff/{userId}", Tags: []string{tagStaff},
		Summary: "Get one staff member",
		Errors:  []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, in *StaffIDInput) (*StaffOutput, error) {
		m, err := svc.Get(ctx, uuid.MustParse(in.UserID))
		if err != nil {
			return nil, err
		}
		return &StaffOutput{Body: toStaff(m)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateStaff", Method: http.MethodPatch, Path: "/v1/staff/{userId}", Tags: []string{tagStaff},
		Summary:     "Edit a staff member's details; send only what changes (system administrator)",
		Description: "Names, email and language also change the login at the sign-in service. A deactivated account can't be edited (reactivate it first).",
		Errors:      withBadGateway,
	}, func(ctx context.Context, in *UpdateStaffInput) (*StaffOutput, error) {
		b := in.Body
		c := staff.Changes{GivenNames: b.GivenNames, FamilyName: b.FamilyName, Email: b.Email, Phone: b.Phone,
			StaffNumber: b.StaffNumber, Locale: b.Locale}
		if b.Contract != nil {
			ct := staff.Contract(*b.Contract)
			c.Contract = &ct
		}
		m, err := svc.Update(ctx, uuid.MustParse(in.UserID), b.Version, c)
		if err != nil {
			return nil, err
		}
		return &StaffOutput{Body: toStaff(m)}, nil
	})

	transition := func(id, path, summary, description string,
		run func(ctx context.Context, id uuid.UUID, version int, reason string) (staff.Member, error)) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: "/v1/staff/{userId}/" + path, Tags: []string{tagStaff},
			Summary: summary, Description: description, Errors: withBadGateway,
		}, func(ctx context.Context, in *StaffVersionInput) (*StaffOutput, error) {
			m, err := run(ctx, uuid.MustParse(in.UserID), in.Body.Version, in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &StaffOutput{Body: toStaff(m)}, nil
		})
	}
	transition("resendStaffInvite", "invite", "Send an invited staff member a fresh invite link (7 days)",
		"Only for accounts still `invited`.",
		func(ctx context.Context, id uuid.UUID, v int, _ string) (staff.Member, error) {
			return svc.ResendInvite(ctx, id, v)
		})
	transition("suspendStaff", "suspend", "Stop an active account from signing in for now; roles are kept",
		"Not your own account (`staff.self`).", svc.Suspend)
	transition("reactivateStaff", "reactivate", "Let a suspended or deactivated account sign in again",
		"A re-hire gets their old account back, with its history. Roles ended at deactivation are not restored: grant them again.", svc.Reactivate)

	huma.Register(api, huma.Operation{
		OperationID: "deactivateStaff", Method: http.MethodPost, Path: "/v1/staff/{userId}/deactivate", Tags: []string{tagStaff},
		Summary: "Close the account of someone who left; their roles end the same day",
		Description: "Every current role assignment is revoked in the same transaction. Refused with `role.last_holder` (409) " +
			"when the person is the last holder of a critical role (system administrator, VC, registrar, bursar): appoint " +
			"someone else first. Not your own account. Accounts are never deleted.",
		Errors: withBadGateway,
	}, func(ctx context.Context, in *StaffVersionInput) (*DeactivateStaffOutput, error) {
		res, err := svc.Deactivate(ctx, uuid.MustParse(in.UserID), in.Body.Version, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		out := &DeactivateStaffOutput{}
		out.Body.StaffMember, out.Body.RolesEnded = toStaff(res.Member), res.RolesEnded
		return out, nil
	})
}

// ---------- mapping ----------

func toStaff(m staff.Member) StaffMember {
	return StaffMember{
		UserID: m.UserID.String(), PersonID: m.PersonID.String(), GivenNames: m.GivenNames, FamilyName: m.FamilyName,
		StaffNumber: m.StaffNumber, Contract: string(m.Contract), Email: m.Email, Phone: m.Phone, Locale: m.Locale,
		Status: string(m.Status), InviteExpired: m.InviteExpired(time.Now()), InvitedAt: utc(m.InvitedAt),
		InviteExpiresAt: utc(m.InviteExpiresAt), ActivatedAt: utc(m.ActivatedAt), DeactivatedAt: utc(m.DeactivatedAt),
		Version: m.Version, CreatedAt: m.CreatedAt.UTC(),
	}
}

// withBadGateway: the manage errors plus 502, for calls that reach the sign-in service.
var withBadGateway = append(slices.Clone(manageErrors), http.StatusBadGateway)

// The cursor is the last row's sort key (family name, given names, user id), base64url-encoded.
func encodeStaffCursor(m staff.Member) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join([]string{m.FamilyName, m.GivenNames, m.UserID.String()}, "\x1f")))
}

func decodeStaffCursor(s string) (staff.Member, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return staff.Member{}, false
	}
	parts := strings.Split(string(raw), "\x1f")
	if len(parts) != 3 {
		return staff.Member{}, false
	}
	id, err := uuid.Parse(parts[2])
	if err != nil {
		return staff.Member{}, false
	}
	return staff.Member{FamilyName: parts[0], GivenNames: parts[1], UserID: id}, true
}
