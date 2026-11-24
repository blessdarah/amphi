package lifecyclehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/lifecycle/registration"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type SlotWire struct {
	Day   int    `json:"day" minimum:"1" maximum:"7" doc:"1 = Monday … 7 = Sunday"`
	Start string `json:"start" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" example:"08:00"`
	End   string `json:"end" pattern:"^([01][0-9]|2[0-4]):[0-5][0-9]$" example:"10:00"`
}

type LecturerWire struct {
	PersonID string `json:"personId" format:"uuid"`
	Name     string `json:"name"`
}

type OfferingWire struct {
	ID            string         `json:"id" format:"uuid"`
	SemesterID    string         `json:"semesterId" format:"uuid"`
	CourseID      string         `json:"courseId" format:"uuid"`
	DepartmentID  string         `json:"departmentId" format:"uuid" doc:"The course's owning department"`
	CourseCode    string         `json:"courseCode" example:"CSC201"`
	Title         string         `json:"title" doc:"In the caller's language"`
	Group         string         `json:"group" example:"G1"`
	Credits       int            `json:"credits"`
	Capacity      *int           `json:"capacity,omitempty" doc:"Empty: no limit"`
	SeatsTaken    int            `json:"seatsTaken" doc:"Registered students"`
	SeatsLeft     *int           `json:"seatsLeft,omitempty"`
	Lecturers     []LecturerWire `json:"lecturers"`
	Slots         []SlotWire     `json:"slots" doc:"Weekly class times, used for clash checks until timetabling (A-16)"`
	Status        string         `json:"status" enum:"draft,submitted,approved,returned,withdrawn"`
	ReturnComment string         `json:"returnComment,omitempty"`
	SubmittedAt   *time.Time     `json:"submittedAt,omitempty"`
	DecidedAt     *time.Time     `json:"decidedAt,omitempty"`
	Version       int            `json:"version"`
}

type OfferingBody struct {
	Group     string     `json:"group" pattern:"^[A-Z0-9]{1,8}$" example:"G1"`
	Capacity  *int       `json:"capacity,omitempty" minimum:"1" maximum:"5000" doc:"Empty: no limit"`
	Lecturers []string   `json:"lecturers" maxItems:"10" doc:"Staff, by person id"`
	Slots     []SlotWire `json:"slots" maxItems:"14"`
}

type CreateOfferingInput struct {
	SemesterID string `path:"semesterId" format:"uuid"`
	Body       struct {
		CourseID string `json:"courseId" format:"uuid"`
		OfferingBody
	}
}

type UpdateOfferingInput struct {
	OfferingID string `path:"offeringId" format:"uuid"`
	Body       struct {
		Version int `json:"version" minimum:"1"`
		OfferingBody
	}
}

type OfferingIDInput struct {
	OfferingID string `path:"offeringId" format:"uuid"`
}

type OfferingVersionInput struct {
	OfferingID string `path:"offeringId" format:"uuid"`
	Version    int    `query:"version" required:"true" minimum:"1"`
}

type WithdrawOfferingInput struct {
	OfferingID string `path:"offeringId" format:"uuid"`
	Body       struct {
		Version int `json:"version" minimum:"1"`
	}
}

type ListOfferingsInput struct {
	SemesterID   string `path:"semesterId" format:"uuid"`
	DepartmentID string `query:"departmentId" format:"uuid" doc:"One department"`
	CourseID     string `query:"courseId" format:"uuid"`
	Status       string `query:"status" enum:"draft,submitted,approved,returned,withdrawn"`
	LecturerID   string `query:"lecturerId" format:"uuid" doc:"Offerings this person teaches"`
}

type DepartmentBatchInput struct {
	SemesterID string `path:"semesterId" format:"uuid"`
	Body       struct {
		DepartmentID string `json:"departmentId" format:"uuid"`
	}
}

type DecideOfferingsInput struct {
	SemesterID string `path:"semesterId" format:"uuid"`
	Body       struct {
		DepartmentID string `json:"departmentId" format:"uuid"`
		Approve      bool   `json:"approve"`
		Comment      string `json:"comment,omitempty" maxLength:"1000" doc:"Required when returning"`
	}
}

type OfferingOutput struct{ Body OfferingWire }

type OfferingsOutput struct {
	Body struct {
		Items []OfferingWire `json:"items"`
	}
}

type StudentRowWire struct {
	ID        string `json:"id" format:"uuid"`
	Matricule string `json:"matricule"`
	Name      string `json:"name"`
	Level     int    `json:"level"`
}

type ClassListOutput struct {
	Body struct {
		Items []StudentRowWire `json:"items"`
	}
}

// ---------- mapping ----------

func toSlots(ss []registration.Slot) []SlotWire {
	out := make([]SlotWire, 0, len(ss))
	for _, s := range ss {
		out = append(out, SlotWire{Day: s.Day, Start: registration.FormatClock(s.Start), End: registration.FormatClock(s.End)})
	}
	return out
}

func fromSlots(ws []SlotWire) ([]registration.Slot, error) {
	out := make([]registration.Slot, 0, len(ws))
	for _, w := range ws {
		start, err := registration.ParseClock(w.Start)
		if err != nil {
			return nil, err
		}
		end := 24 * 60
		if w.End != "24:00" {
			if end, err = registration.ParseClock(w.End); err != nil {
				return nil, err
			}
		}
		out = append(out, registration.Slot{Day: w.Day, Start: start, End: end})
	}
	return out, nil
}

func toOffering(ctx context.Context, o registration.Offering, names map[uuid.UUID]string) OfferingWire {
	w := OfferingWire{ID: o.ID.String(), SemesterID: o.SemesterID.String(), CourseID: o.CourseID.String(),
		DepartmentID: o.DepartmentID.String(), CourseCode: o.CourseCode, Title: o.Title(i18n.LocaleFrom(ctx)), Group: o.Group,
		Credits: o.Credits, Capacity: o.Capacity, SeatsTaken: o.SeatsTaken, SeatsLeft: o.SeatsLeft(), Lecturers: []LecturerWire{},
		Slots: toSlots(o.Slots), Status: string(o.Status), ReturnComment: o.ReturnComment, SubmittedAt: o.SubmittedAt,
		DecidedAt: o.DecidedAt, Version: o.Version}
	for _, p := range o.Lecturers {
		w.Lecturers = append(w.Lecturers, LecturerWire{PersonID: p.String(), Name: names[p]})
	}
	return w
}

func toOfferings(ctx context.Context, vs []registration.OfferingView) *OfferingsOutput {
	out := &OfferingsOutput{}
	out.Body.Items = make([]OfferingWire, 0, len(vs))
	for _, v := range vs {
		out.Body.Items = append(out.Body.Items, toOffering(ctx, v.Offering, v.LecturerNames))
	}
	return out
}

func offeringInput(b OfferingBody) (registration.OfferingInput, error) {
	slots, err := fromSlots(b.Slots)
	if err != nil {
		return registration.OfferingInput{}, err
	}
	lecturers := make([]uuid.UUID, 0, len(b.Lecturers))
	for _, l := range b.Lecturers {
		id, err := uuid.Parse(l)
		if err != nil {
			return registration.OfferingInput{}, huma.Error422UnprocessableEntity("lecturers: person ids")
		}
		lecturers = append(lecturers, id)
	}
	return registration.OfferingInput{Group: b.Group, Capacity: b.Capacity, Lecturers: lecturers, Slots: slots}, nil
}

func toStudentRow(r registration.StudentRow) StudentRowWire {
	return StudentRowWire{ID: r.ID.String(), Matricule: r.Matricule, Name: r.Name, Level: r.Level}
}

var registrationErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict,
	http.StatusUnprocessableEntity}

func m07(id, method, path, tag, summary string) huma.Operation {
	return huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tag},
		Metadata: map[string]any{"module": "M07"}, Summary: summary, Errors: registrationErrors}
}

// RegisterOfferings adds A-15: a semester's offerings, drafted by the HOD and approved by the Dean.
func RegisterOfferings(api huma.API, s *registration.Service) {
	one := func(ctx context.Context, v registration.OfferingView, err error) (*OfferingOutput, error) {
		if err != nil {
			return nil, err
		}
		return &OfferingOutput{Body: toOffering(ctx, v.Offering, v.LecturerNames)}, nil
	}
	many := func(ctx context.Context, vs []registration.OfferingView, err error) (*OfferingsOutput, error) {
		if err != nil {
			return nil, err
		}
		return toOfferings(ctx, vs), nil
	}

	huma.Register(api, m07("listOfferings", http.MethodGet, "/v1/semesters/{semesterId}/offerings", tagOfferings,
		"A semester's offerings, by course and group (A-15)"),
		func(ctx context.Context, in *ListOfferingsInput) (*OfferingsOutput, error) {
			f := registration.OfferingFilter{SemesterID: must(in.SemesterID), CourseID: optID(&in.CourseID), LecturerID: optID(&in.LecturerID)}
			if in.DepartmentID != "" {
				f.Departments = []uuid.UUID{must(in.DepartmentID)}
			}
			if in.Status != "" {
				st := registration.OfferingStatus(in.Status)
				f.Status = &st
			}
			vs, err := s.ListOfferings(ctx, f)
			return many(ctx, vs, err)
		})

	create := m07("createOffering", http.MethodPost, "/v1/semesters/{semesterId}/offerings", tagOfferings, "Draft an offering of a course (A-15)")
	create.DefaultStatus = http.StatusCreated
	huma.Register(api, create, func(ctx context.Context, in *CreateOfferingInput) (*OfferingOutput, error) {
		oi, err := offeringInput(in.Body.OfferingBody)
		if err != nil {
			return nil, err
		}
		v, err := s.CreateOffering(ctx, must(in.SemesterID), must(in.Body.CourseID), oi)
		return one(ctx, v, err)
	})

	start := m07("startOfferingsFromCurriculum", http.MethodPost, "/v1/semesters/{semesterId}/offerings/start-from-curriculum", tagOfferings,
		"Draft a first group of every course the curriculum needs this semester (A-15)")
	start.Description = "For the department's own courses that an approved curriculum puts in this semester and that have no offering yet. " +
		"Lecturers and capacity are left to fill in."
	huma.Register(api, start, func(ctx context.Context, in *DepartmentBatchInput) (*OfferingsOutput, error) {
		vs, err := s.StartFromCurriculum(ctx, must(in.SemesterID), must(in.Body.DepartmentID))
		return many(ctx, vs, err)
	})

	huma.Register(api, m07("submitOfferings", http.MethodPost, "/v1/semesters/{semesterId}/offerings/submit", tagOfferings,
		"Send the department's draft and returned offerings to the Dean (A-15)"),
		func(ctx context.Context, in *DepartmentBatchInput) (*OfferingsOutput, error) {
			vs, err := s.SubmitOfferings(ctx, must(in.SemesterID), must(in.Body.DepartmentID))
			return many(ctx, vs, err)
		})

	huma.Register(api, m07("decideOfferings", http.MethodPost, "/v1/semesters/{semesterId}/offerings/decision", tagOfferings,
		"Approve or return a department's submitted offerings (Dean, A-15)"),
		func(ctx context.Context, in *DecideOfferingsInput) (*OfferingsOutput, error) {
			vs, err := s.DecideOfferings(ctx, must(in.SemesterID), must(in.Body.DepartmentID), in.Body.Approve, in.Body.Comment)
			return many(ctx, vs, err)
		})

	huma.Register(api, m07("getOffering", http.MethodGet, "/v1/offerings/{offeringId}", tagOfferings, "One offering"),
		func(ctx context.Context, in *OfferingIDInput) (*OfferingOutput, error) {
			v, err := s.GetOffering(ctx, must(in.OfferingID))
			return one(ctx, v, err)
		})

	update := m07("updateOffering", http.MethodPut, "/v1/offerings/{offeringId}", tagOfferings, "Change an offering's plan (A-15)")
	update.Description = "A draft or returned offering takes any change. Once approved, only the lecturers and the capacity " +
		"(never below the seats taken) can change; anything else is a new offering."
	huma.Register(api, update, func(ctx context.Context, in *UpdateOfferingInput) (*OfferingOutput, error) {
		oi, err := offeringInput(in.Body.OfferingBody)
		if err != nil {
			return nil, err
		}
		v, err := s.UpdateOffering(ctx, must(in.OfferingID), in.Body.Version, oi)
		return one(ctx, v, err)
	})

	del := m07("deleteOffering", http.MethodDelete, "/v1/offerings/{offeringId}", tagOfferings, "Delete a draft or returned offering")
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *OfferingVersionInput) (*struct{}, error) {
		return nil, s.DeleteOffering(ctx, must(in.OfferingID), in.Version)
	})

	huma.Register(api, m07("withdrawOffering", http.MethodPost, "/v1/offerings/{offeringId}/withdraw", tagOfferings,
		"Take an approved offering out of registration (nobody may be registered on it)"),
		func(ctx context.Context, in *WithdrawOfferingInput) (*OfferingOutput, error) {
			v, err := s.WithdrawOffering(ctx, must(in.OfferingID), in.Body.Version)
			return one(ctx, v, err)
		})

	huma.Register(api, m07("getClassList", http.MethodGet, "/v1/offerings/{offeringId}/class-list", tagOfferings,
		"The students registered on an offering (its lecturers, and whoever reads the department's offerings)"),
		func(ctx context.Context, in *OfferingIDInput) (*ClassListOutput, error) {
			rows, err := s.ClassList(ctx, must(in.OfferingID))
			if err != nil {
				return nil, err
			}
			out := &ClassListOutput{}
			out.Body.Items = make([]StudentRowWire, 0, len(rows))
			for _, r := range rows {
				out.Body.Items = append(out.Body.Items, toStudentRow(r))
			}
			return out, nil
		})
}
