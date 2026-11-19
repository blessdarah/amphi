package foundationhttp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
)

// A-03 faculties and departments (Paper P0-03): unit details, the structure tree, and head
// appointments (registrar proposes, Dean or VC confirms).

const onboardingNote = " While the school is onboarding, the system administrator may do this too."

// ---------- unit details ----------

// UnitDetails are on every faculty, school and department.
type UnitDetails struct {
	Established string `json:"established,omitempty" format:"date" doc:"The day it was founded"`
	Colour      string `json:"colour,omitempty" enum:"blue,sun,peach,sage,lilac,teal,rose,stone" doc:"Its colour on lists and the org chart"`
}

// NewUnitDetails are the optional details sent when creating a unit.
type NewUnitDetails struct {
	Established string `json:"established,omitempty" format:"date" doc:"The day it was founded; not in the future"`
	Colour      string `json:"colour,omitempty" enum:"blue,sun,peach,sage,lilac,teal,rose,stone"`
}

func (n NewUnitDetails) details() (orgunit.Details, error) {
	d := orgunit.Details{Colour: n.Colour}
	if n.Established != "" {
		t, err := parseDay("established", n.Established)
		if err != nil {
			return d, err
		}
		d.Established = &t
	}
	return d, nil
}

// EditUnitBody is PATCH on a faculty or department: send only what changes.
type EditUnitBody struct {
	Version     int     `json:"version" minimum:"1" doc:"The version you last read"`
	NameEN      *string `json:"nameEn,omitempty" minLength:"1" maxLength:"200"`
	NameFR      *string `json:"nameFr,omitempty" minLength:"1" maxLength:"200"`
	Established *string `json:"established,omitempty" doc:"YYYY-MM-DD; empty clears it"`
	Colour      *string `json:"colour,omitempty" enum:",blue,sun,peach,sage,lilac,teal,rose,stone" doc:"Empty clears it"`
}

func (b EditUnitBody) changes() (orgunit.Changes, error) {
	ch := orgunit.Changes{NameEN: b.NameEN, NameFR: b.NameFR, Colour: b.Colour}
	if b.Established != nil {
		t := time.Time{} // zero clears
		if *b.Established != "" {
			var err error
			if t, err = parseDay("established", *b.Established); err != nil {
				return ch, err
			}
		}
		ch.Established = &t
	}
	return ch, nil
}

func parseDay(field, s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return t, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": "a date, YYYY-MM-DD"})
	}
	return t, nil
}

func toDetails(u orgunit.Unit) UnitDetails {
	d := UnitDetails{Colour: u.Colour}
	if u.Established != nil {
		d.Established = u.Established.Format(time.DateOnly)
	}
	return d
}

// ---------- the structure tree ----------

type UnitHead struct {
	UserID        string     `json:"userId" format:"uuid"`
	Name          string     `json:"name"`
	From          time.Time  `json:"from"`
	To            *time.Time `json:"to,omitempty"`
	AppointmentID string     `json:"appointmentId,omitempty" format:"uuid" doc:"For a proposed head: the appointment waiting"`
}

type StructureUnit struct {
	ID          string          `json:"id" format:"uuid"`
	Type        string          `json:"type" enum:"faculty,school,department"`
	Code        string          `json:"code"`
	Name        string          `json:"name" doc:"In the caller's language"`
	NameEN      string          `json:"nameEn"`
	NameFR      string          `json:"nameFr"`
	Status      string          `json:"status" enum:"proposed,active,archived"`
	Version     int             `json:"version"`
	Head        *UnitHead       `json:"head,omitempty" doc:"The Dean or head of department today; absent: vacant"`
	Pending     *UnitHead       `json:"pending,omitempty" doc:"Proposed, waiting for confirmation"`
	Programmes  int             `json:"programmes" doc:"Open programmes (a faculty: its departments')"`
	Courses     int             `json:"courses" doc:"Active courses (a faculty: its departments')"`
	Students    int             `json:"students" doc:"Students still studying (faculties only)"`
	Vacant      int             `json:"vacant" doc:"Empty head posts here and below"`
	Departments []StructureUnit `json:"departments,omitempty"`
	UnitDetails
}

type StructureInput struct {
	Archived bool `query:"archived" doc:"Include archived units"`
}

type StructureOutput struct {
	Body struct {
		Faculties []StructureUnit `json:"faculties"`
		Vacant    int             `json:"vacant" doc:"Empty head posts in the whole structure"`
	}
}

// ---------- head appointments ----------

type HeadAppointment struct {
	ID             string     `json:"id" format:"uuid"`
	UnitID         string     `json:"unitId" format:"uuid"`
	Role           string     `json:"role" enum:"dean,hod"`
	UserID         string     `json:"userId" format:"uuid"`
	Name           string     `json:"name,omitempty" doc:"The person appointed (in lists)"`
	ValidFrom      time.Time  `json:"validFrom"`
	ValidTo        *time.Time `json:"validTo,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	Status         string     `json:"status" enum:"pending,confirmed,declined,withdrawn"`
	ProposedBy     string     `json:"proposedBy" format:"uuid"`
	DecidedBy      string     `json:"decidedBy,omitempty" format:"uuid"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
	DecisionReason string     `json:"decisionReason,omitempty"`
	AssignmentID   string     `json:"assignmentId,omitempty" format:"uuid" doc:"The role assignment, once confirmed"`
	Version        int        `json:"version"`
	CreatedAt      time.Time  `json:"createdAt"`
}

type HeadAppointmentOutput struct{ Body HeadAppointment }

type ProposeHeadInput struct {
	Body struct {
		UnitID    string     `json:"unitId" format:"uuid" doc:"An active faculty or school (Dean) or department (head)"`
		Role      string     `json:"role" enum:"dean,hod"`
		UserID    string     `json:"userId" format:"uuid" doc:"Someone with an account"`
		ValidFrom *time.Time `json:"validFrom,omitempty" doc:"Default: now. Not in the past"`
		ValidTo   *time.Time `json:"validTo,omitempty" doc:"End of the term"`
		Reason    string     `json:"reason,omitempty" maxLength:"500" doc:"e.g. the Senate minute"`
	}
}

type AppointmentIDInput struct {
	AppointmentID string `path:"appointmentId" format:"uuid"`
	Body          struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Required to decline"`
	}
}

type ListAppointmentsInput struct {
	UnitID   string `query:"unitId" format:"uuid"`
	Status   string `query:"status" enum:"pending,confirmed,declined,withdrawn"`
	ToDecide bool   `query:"toDecide" doc:"Only the pending ones you can confirm or decline"`
	Limit    int    `query:"limit" minimum:"1" maximum:"100" default:"50"`
}

type ListAppointmentsOutput struct {
	Body struct {
		Items []HeadAppointment `json:"items"`
	}
}

// RegisterStructure adds the structure tree and head appointments.
func RegisterStructure(api huma.API, units *orgunit.Service, people *roles.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "getStructure", Method: http.MethodGet, Path: "/v1/structure", Tags: []string{tagFaculties},
		Summary: "The structure as a tree, with heads and counts (anyone signed in)",
		Description: "Every faculty and school with its departments, by code: who heads each one, the appointment waiting " +
			"for confirmation, open programmes, active courses and current students (US-M01-10). Refused proposals never show.",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *StructureInput) (*StructureOutput, error) {
		s, err := units.Structure(ctx, in.Archived)
		if err != nil {
			return nil, err
		}
		out := &StructureOutput{}
		out.Body.Faculties = make([]StructureUnit, 0, len(s.Faculties))
		for _, f := range s.Faculties {
			out.Body.Faculties = append(out.Body.Faculties, toStructureUnit(ctx, f))
		}
		out.Body.Vacant = s.Vacant()
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "proposeHead", Method: http.MethodPost, Path: "/v1/head-appointments", Tags: []string{tagRoles},
		Summary: "Propose a Dean or head of department (registrar)",
		Description: "The Dean of the faculty confirms a head of department (the Vice-Chancellor when there is no Dean); the " +
			"Vice-Chancellor confirms a Dean. Nobody may hold the post for part of the term (`role.post_taken`), and one " +
			"appointment waits per post (`role.appointment_waiting`). The system administrator can still assign directly.",
		DefaultStatus: http.StatusCreated,
		Errors:        manageErrors,
	}, func(ctx context.Context, in *ProposeHeadInput) (*HeadAppointmentOutput, error) {
		b := in.Body
		a, err := people.ProposeHead(ctx, uuid.MustParse(b.UnitID), b.Role, uuid.MustParse(b.UserID), b.ValidFrom, b.ValidTo, b.Reason)
		if err != nil {
			return nil, err
		}
		return &HeadAppointmentOutput{Body: toAppointment(a)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listHeadAppointments", Method: http.MethodGet, Path: "/v1/head-appointments", Tags: []string{tagRoles},
		Summary: "Head appointments, newest first",
		Description: "The registrar, the Vice-Chancellor and whoever reads roles see them all. `toDecide=true` lists only the " +
			"pending ones you can confirm or decline: a Dean's comes this way.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, in *ListAppointmentsInput) (*ListAppointmentsOutput, error) {
		f := roles.AppointmentFilter{ToDecide: in.ToDecide}
		if in.UnitID != "" {
			id := uuid.MustParse(in.UnitID)
			f.UnitID = &id
		}
		if in.Status != "" {
			st := roles.AppointmentStatus(in.Status)
			f.Status = &st
		}
		list, err := people.Appointments(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := &ListAppointmentsOutput{}
		out.Body.Items = make([]HeadAppointment, 0, len(list))
		for _, a := range list {
			out.Body.Items = append(out.Body.Items, toAppointment(a))
		}
		return out, nil
	})

	decide := func(id, verb, summary, doc string, fn func(context.Context, uuid.UUID, int, string) (roles.Appointment, error)) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: "/v1/head-appointments/{appointmentId}/" + verb, Tags: []string{tagRoles},
			Summary: summary, Description: doc, Errors: manageErrors,
		}, func(ctx context.Context, in *AppointmentIDInput) (*HeadAppointmentOutput, error) {
			a, err := fn(ctx, uuid.MustParse(in.AppointmentID), in.Body.Version, in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &HeadAppointmentOutput{Body: toAppointment(a)}, nil
		})
	}
	decide("confirmHead", "confirm", "Confirm a proposed head (the faculty's Dean, or the Vice-Chancellor)",
		"Grants the role from the start of the term (now, if that has passed). Whoever proposed it can't confirm it "+
			"(`role.own_appointment`, 403), nor can the person appointed.",
		func(ctx context.Context, id uuid.UUID, v int, _ string) (roles.Appointment, error) {
			return people.ConfirmHead(ctx, id, v)
		})
	decide("declineHead", "decline", "Decline a proposed head, with a reason", "The registrar sees the reason.",
		people.DeclineHead)
	decide("withdrawHead", "withdraw", "Withdraw a head appointment nobody has decided yet (registrar)", "",
		func(ctx context.Context, id uuid.UUID, v int, _ string) (roles.Appointment, error) {
			return people.WithdrawHead(ctx, id, v)
		})
}

func toStructureUnit(ctx context.Context, n orgunit.Node) StructureUnit {
	u := StructureUnit{ID: n.ID.String(), Type: string(n.Type), Code: n.Code, Name: n.Name(i18n.LocaleFrom(ctx)),
		NameEN: n.NameEN, NameFR: n.NameFR, Status: string(n.Status), Version: n.Version, Head: toHead(n.Head),
		Pending: toHead(n.Pending), Programmes: n.Programmes, Courses: n.Courses, Students: n.Students, Vacant: n.Vacant(),
		UnitDetails: toDetails(n.Unit)}
	for _, d := range n.Departments {
		u.Departments = append(u.Departments, toStructureUnit(ctx, d))
	}
	return u
}

func toHead(h *orgunit.Head) *UnitHead {
	if h == nil {
		return nil
	}
	out := &UnitHead{UserID: h.UserID.String(), Name: h.Name, From: h.From.UTC(), To: utc(h.To)}
	if h.AppointmentID != nil {
		out.AppointmentID = h.AppointmentID.String()
	}
	return out
}

func toAppointment(a roles.Appointment) HeadAppointment {
	out := HeadAppointment{ID: a.ID.String(), UnitID: a.UnitID.String(), Role: a.Role, UserID: a.UserID.String(),
		Name: a.Name(), ValidFrom: a.ValidFrom.UTC(), ValidTo: utc(a.ValidTo), Reason: a.Reason, Status: string(a.Status),
		ProposedBy: a.ProposedBy.String(), DecidedAt: utc(a.DecidedAt), DecisionReason: a.DecisionReason,
		Version: a.Version, CreatedAt: a.CreatedAt.UTC()}
	if a.DecidedBy != nil {
		out.DecidedBy = a.DecidedBy.String()
	}
	if a.AssignmentID != nil {
		out.AssignmentID = a.AssignmentID.String()
	}
	return out
}
