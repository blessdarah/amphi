package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/roles"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type CatalogueRole struct {
	Key      string `json:"key" example:"hod"`
	Name     string `json:"name" doc:"In the caller's language"`
	Scope    string `json:"scope" enum:"institution,faculty,department" doc:"What scopeId must be: none, a faculty or school, a department"`
	Critical bool   `json:"critical" doc:"Its last current holder can't be revoked"`
}

type CatalogueOutput struct {
	Body struct {
		Roles []CatalogueRole `json:"roles"`
	}
}

type RoleAssignment struct {
	ID           string     `json:"id" format:"uuid"`
	UserID       string     `json:"userId" format:"uuid"`
	Role         string     `json:"role" example:"hod"`
	RoleName     string     `json:"roleName" doc:"In the caller's language"`
	Scope        string     `json:"scope" enum:"institution,faculty,department,level,course,offering,relationship,session,office,hall,clinic,self"`
	ScopeID      string     `json:"scopeId,omitempty" format:"uuid" doc:"The unit the role is over; absent for institution-wide roles"`
	ValidFrom    time.Time  `json:"validFrom"`
	ValidTo      *time.Time `json:"validTo,omitempty" doc:"Absent: until revoked"`
	Acting       bool       `json:"acting" doc:"Standing in for someone; always has an end date"`
	State        string     `json:"state" enum:"scheduled,active,expired,revoked"`
	Reason       string     `json:"reason,omitempty"`
	GrantedBy    string     `json:"grantedBy" format:"uuid"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty"`
	RevokedBy    string     `json:"revokedBy,omitempty" format:"uuid"`
	RevokeReason string     `json:"revokeReason,omitempty"`
	Version      int        `json:"version" doc:"Send this back when you change or revoke the assignment"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type RoleAssignmentOutput struct{ Body RoleAssignment }

type AssignRoleInput struct {
	Body struct {
		UserID    string     `json:"userId" format:"uuid" doc:"The person's account (see GET /v1/people)"`
		Role      string     `json:"role" minLength:"1" maxLength:"40" example:"hod" doc:"A key from GET /v1/roles"`
		ScopeID   string     `json:"scopeId,omitempty" format:"uuid" doc:"Faculty or school for faculty roles, department for department roles, none for institution roles"`
		ValidFrom *time.Time `json:"validFrom,omitempty" doc:"Default now; can't be in the past"`
		ValidTo   *time.Time `json:"validTo,omitempty" doc:"Optional end; required for an acting role"`
		Acting    bool       `json:"acting,omitempty" doc:"Standing in for someone, e.g. acting Dean while the Dean travels"`
		Reason    string     `json:"reason,omitempty" maxLength:"500" doc:"e.g. the appointment letter reference; kept in the audit log"`
	}
}

type AssignRoleOutput struct {
	Location string `header:"Location"`
	Body     RoleAssignment
}

type ListRoleAssignmentsInput struct {
	UserID  string `query:"userId" format:"uuid" doc:"Only this person's assignments (your own need no special role)"`
	Role    string `query:"role" maxLength:"40"`
	ScopeID string `query:"scopeId" format:"uuid" doc:"Only roles over this unit, e.g. who heads a department"`
	State   string `query:"state" enum:"scheduled,active,expired,revoked,current" doc:"current = scheduled or active. Default: all"`
	Limit   int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	Before  string `query:"before" format:"uuid" doc:"nextBefore from the previous page"`
}

type RoleAssignmentPage struct {
	Items      []RoleAssignment `json:"items"`
	NextBefore string           `json:"nextBefore,omitempty" doc:"Pass as ?before= for the next page (newest first); absent on the last page"`
}

type ListRoleAssignmentsOutput struct{ Body RoleAssignmentPage }

type RoleAssignmentIDInput struct {
	AssignmentID string `path:"assignmentId" format:"uuid"`
}

type ChangeRoleEndInput struct {
	AssignmentID string `path:"assignmentId" format:"uuid"`
	Body         struct {
		Version int        `json:"version" minimum:"1" doc:"The version you last read"`
		ValidTo *time.Time `json:"validTo" required:"false" doc:"The new end; null removes it (not for acting roles)"`
	}
}

type RevokeRoleInput struct {
	AssignmentID string `path:"assignmentId" format:"uuid"`
	Body         struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	}
}

type PersonView struct {
	UserID     string `json:"userId" format:"uuid"`
	PersonID   string `json:"personId" format:"uuid"`
	GivenNames string `json:"givenNames"`
	FamilyName string `json:"familyName"`
	Active     bool   `json:"active" doc:"False when the account is disabled; disabled accounts can't be given roles"`
}

type ListPeopleInput struct {
	Q     string `query:"q" maxLength:"100" doc:"Part of the given names or family name"`
	Limit int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After string `query:"after" format:"uuid" doc:"nextAfter from the previous page"`
}

type ListPeopleOutput struct {
	Body struct {
		Items     []PersonView `json:"items"`
		NextAfter string       `json:"nextAfter,omitempty"`
	}
}

// ---------- operations ----------

// RegisterRoles adds the role catalogue, role assignments and people list (M04) to api.
func RegisterRoles(api huma.API, svc *roles.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "listRoles", Method: http.MethodGet, Path: "/v1/roles", Tags: []string{tagRoles},
		Summary: "The role catalogue: which roles can be granted, and over what (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*CatalogueOutput, error) {
		out := &CatalogueOutput{}
		locale := i18n.LocaleFrom(ctx)
		for _, r := range roles.Catalogue {
			out.Body.Roles = append(out.Body.Roles, CatalogueRole{Key: r.Key, Name: i18n.T(locale, "role.name."+r.Key),
				Scope: string(r.Scope), Critical: r.Critical})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "assignRole", Method: http.MethodPost, Path: "/v1/role-assignments", Tags: []string{tagRoles},
		Summary: "Give a person a role over a unit, from a date (system administrator)",
		Description: "Only a system administrator grants, changes and revokes roles (A-02). " +
			"Nobody grants a role to themselves (`role.self`, 403). `role.already_held` (409) means the person already holds it over " +
			"that unit for part of the period. An acting role needs `validTo`.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *AssignRoleInput) (*AssignRoleOutput, error) {
		b := in.Body
		var scope *uuid.UUID
		if b.ScopeID != "" {
			id := uuid.MustParse(b.ScopeID)
			scope = &id
		}
		a, err := svc.Assign(ctx, uuid.MustParse(b.UserID), b.Role, scope, b.ValidFrom, b.ValidTo, b.Acting, b.Reason)
		if err != nil {
			return nil, err
		}
		return &AssignRoleOutput{Location: "/v1/role-assignments/" + a.ID.String(), Body: toAssignment(ctx, a)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listRoleAssignments", Method: http.MethodGet, Path: "/v1/role-assignments", Tags: []string{tagRoles},
		Summary: "Find role assignments by person, role, unit or state, newest first",
		Description: "Your own (`userId` = you) for anyone; everyone's with role.read (system administrator, registrar, Vice-Chancellor). " +
			"Who heads a department now: `?scopeId=<department>&role=hod&state=active`.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, in *ListRoleAssignmentsInput) (*ListRoleAssignmentsOutput, error) {
		f := roles.Filter{Role: in.Role, State: in.State}
		if in.UserID != "" {
			id := uuid.MustParse(in.UserID)
			f.UserID = &id
		}
		if in.ScopeID != "" {
			id := uuid.MustParse(in.ScopeID)
			f.ScopeID = &id
		}
		if in.Before != "" {
			id := uuid.MustParse(in.Before)
			f.Before = &id
		}
		p, err := svc.List(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := RoleAssignmentPage{Items: make([]RoleAssignment, 0, len(p.Items))}
		for _, a := range p.Items {
			out.Items = append(out.Items, toAssignment(ctx, a))
		}
		if p.NextBefore != nil {
			out.NextBefore = p.NextBefore.String()
		}
		return &ListRoleAssignmentsOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getRoleAssignment", Method: http.MethodGet, Path: "/v1/role-assignments/{assignmentId}", Tags: []string{tagRoles},
		Summary: "Get one role assignment (your own, or anyone's with role.read)",
		Errors:  []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, in *RoleAssignmentIDInput) (*RoleAssignmentOutput, error) {
		a, err := svc.Get(ctx, uuid.MustParse(in.AssignmentID))
		if err != nil {
			return nil, err
		}
		return &RoleAssignmentOutput{Body: toAssignment(ctx, a)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "changeRoleAssignmentEnd", Method: http.MethodPatch, Path: "/v1/role-assignments/{assignmentId}", Tags: []string{tagRoles},
		Summary: "Change when a current role assignment ends",
		Description: "Extend an acting period, end a term at a known date, or (`validTo: null`) remove the end of a non-acting role. " +
			"The person, role and unit never change: revoke and assign again instead. Ended assignments can't change (`role.ended`).",
		Errors: manageErrors,
	}, func(ctx context.Context, in *ChangeRoleEndInput) (*RoleAssignmentOutput, error) {
		a, err := svc.ChangeEnd(ctx, uuid.MustParse(in.AssignmentID), in.Body.Version, in.Body.ValidTo)
		if err != nil {
			return nil, err
		}
		return &RoleAssignmentOutput{Body: toAssignment(ctx, a)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "revokeRoleAssignment", Method: http.MethodPost, Path: "/v1/role-assignments/{assignmentId}/revoke", Tags: []string{tagRoles},
		Summary: "End a role assignment now; it stays in the history",
		Description: "Assignments are never deleted. The last current holder of a critical role can't be revoked " +
			"(`role.last_holder`, 409): appoint someone else first.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *RevokeRoleInput) (*RoleAssignmentOutput, error) {
		a, err := svc.Revoke(ctx, uuid.MustParse(in.AssignmentID), in.Body.Version, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		return &RoleAssignmentOutput{Body: toAssignment(ctx, a)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listPeople", Method: http.MethodGet, Path: "/v1/people", Tags: []string{tagPeople},
		Summary: "People with an account, to choose whom to appoint (role.read)",
		Errors:  []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, in *ListPeopleInput) (*ListPeopleOutput, error) {
		var after *uuid.UUID
		if in.After != "" {
			id := uuid.MustParse(in.After)
			after = &id
		}
		people, next, err := svc.People(ctx, in.Q, after, in.Limit)
		if err != nil {
			return nil, err
		}
		out := &ListPeopleOutput{}
		out.Body.Items = make([]PersonView, 0, len(people))
		for _, p := range people {
			out.Body.Items = append(out.Body.Items, PersonView{UserID: p.UserID.String(), PersonID: p.PersonID.String(),
				GivenNames: p.GivenNames, FamilyName: p.FamilyName, Active: p.Active})
		}
		if next != nil {
			out.Body.NextAfter = next.String()
		}
		return out, nil
	})
}

func toAssignment(ctx context.Context, a roles.Assignment) RoleAssignment {
	out := RoleAssignment{
		ID: a.ID.String(), UserID: a.UserID.String(), Role: a.Role, RoleName: i18n.T(i18n.LocaleFrom(ctx), "role.name."+a.Role),
		Scope: string(a.Scope), ValidFrom: a.ValidFrom.UTC(), ValidTo: utc(a.ValidTo), Acting: a.Acting,
		State: string(a.StateAt(time.Now())), Reason: a.Reason, GrantedBy: a.GrantedBy.String(),
		RevokedAt: utc(a.RevokedAt), RevokeReason: a.RevokeReason, Version: a.Version, CreatedAt: a.CreatedAt.UTC(),
	}
	if a.ScopeID != nil {
		out.ScopeID = a.ScopeID.String()
	}
	if a.RevokedBy != nil {
		out.RevokedBy = a.RevokedBy.String()
	}
	return out
}
