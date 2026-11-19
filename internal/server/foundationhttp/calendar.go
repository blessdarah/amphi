package foundationhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/i18n"
)

// Dates are civil dates (YYYY-MM-DD) in the institution's time zone, inclusive at both ends.

// ---------- wire types ----------

type CalendarSemester struct {
	ID       string `json:"id" format:"uuid"`
	Number   int    `json:"number"`
	Name     string `json:"name" doc:"In the caller's language"`
	NameEN   string `json:"nameEn"`
	NameFR   string `json:"nameFr"`
	StartsOn string `json:"startsOn" format:"date"`
	EndsOn   string `json:"endsOn" format:"date"`
}

type CalendarWindow struct {
	ID             string `json:"id" format:"uuid"`
	SemesterID     string `json:"semesterId" format:"uuid"`
	Type           string `json:"type" enum:"course_registration,add_drop,lectures,ca_entry,exam_period,marks_deadline,deliberations,results_publication,resit_period,hall_application"`
	FacultyID      string `json:"facultyId,omitempty" format:"uuid" doc:"Set for a Dean's override for that faculty"`
	StartsOn       string `json:"startsOn" format:"date"`
	EndsOn         string `json:"endsOn" format:"date"`
	OriginalEndsOn string `json:"originalEndsOn,omitempty" format:"date" doc:"The end before it was extended while open"`
	State          string `json:"state" enum:"scheduled,open,extended,closed" doc:"Today, computed from the dates"`
}

type CalendarClosure struct {
	ID       string `json:"id" format:"uuid"`
	Kind     string `json:"kind" enum:"public_holiday,closure"`
	Name     string `json:"name" doc:"In the caller's language"`
	NameEN   string `json:"nameEn"`
	NameFR   string `json:"nameFr"`
	StartsOn string `json:"startsOn" format:"date"`
	EndsOn   string `json:"endsOn" format:"date"`
}

type AcademicYear struct {
	ID          string             `json:"id" format:"uuid"`
	Code        string             `json:"code" example:"2026/27"`
	StartsOn    string             `json:"startsOn" format:"date"`
	EndsOn      string             `json:"endsOn" format:"date"`
	Status      string             `json:"status" enum:"draft,published,closed"`
	Version     int                `json:"version" doc:"One version for the whole calendar: send it back with every change"`
	PublishedAt *time.Time         `json:"publishedAt,omitempty"`
	ClosedAt    *time.Time         `json:"closedAt,omitempty"`
	Semesters   []CalendarSemester `json:"semesters" doc:"Empty in lists"`
	Windows     []CalendarWindow   `json:"windows" doc:"Empty in lists"`
	Closures    []CalendarClosure  `json:"closures" doc:"Empty in lists"`
}

type AcademicYearOutput struct{ Body AcademicYear }

type CreateYearInput struct {
	Body struct {
		Code           string `json:"code" pattern:"^[0-9]{4}/[0-9]{2}$" example:"2027/28"`
		StartsOn       Date   `json:"startsOn" format:"date" example:"2027-09-01"`
		EndsOn         Date   `json:"endsOn,omitempty" format:"date" example:"2028-07-31" doc:"Ignored when copying: the copy keeps the source year's length"`
		CopyFromYearID string `json:"copyFromYearId,omitempty" format:"uuid" doc:"Copy semesters, windows (overrides included) and closures from this year, shifting every date by the gap between the two start dates"`
	}
}

type CreateYearOutput struct {
	Location string `header:"Location"`
	Body     AcademicYear
}

type ListYearsInput struct {
	Status string `query:"status" enum:"draft,published,closed"`
}

type ListYearsOutput struct {
	Body struct {
		Items []AcademicYear `json:"items"`
	}
}

type YearIDInput struct {
	YearID string `path:"yearId" format:"uuid"`
}

type YearVersionInput struct {
	YearID string `path:"yearId" format:"uuid"`
	Body   struct {
		Version int `json:"version" minimum:"1"`
	}
}

type EditYearInput struct {
	YearID string `path:"yearId" format:"uuid"`
	Body   struct {
		Version  int     `json:"version" minimum:"1"`
		Code     *string `json:"code,omitempty" pattern:"^[0-9]{4}/[0-9]{2}$"`
		StartsOn *Date   `json:"startsOn,omitempty" format:"date"`
		EndsOn   *Date   `json:"endsOn,omitempty" format:"date"`
	}
}

type DeleteYearInput struct {
	YearID  string `path:"yearId" format:"uuid"`
	Version int    `query:"version" required:"true" minimum:"1"`
}

type SemesterBody struct {
	Version  int    `json:"version" minimum:"1" doc:"The year's version"`
	Number   int    `json:"number" minimum:"1" maximum:"6"`
	NameEN   string `json:"nameEn" minLength:"1" maxLength:"100" example:"First semester"`
	NameFR   string `json:"nameFr" minLength:"1" maxLength:"100" example:"Premier semestre"`
	StartsOn Date   `json:"startsOn" format:"date"`
	EndsOn   Date   `json:"endsOn" format:"date"`
}

type AddSemesterInput struct {
	YearID string `path:"yearId" format:"uuid"`
	Body   SemesterBody
}

type UpdateSemesterInput struct {
	YearID     string `path:"yearId" format:"uuid"`
	SemesterID string `path:"semesterId" format:"uuid"`
	Body       SemesterBody
}

type RemoveSemesterInput struct {
	YearID     string `path:"yearId" format:"uuid"`
	SemesterID string `path:"semesterId" format:"uuid"`
	Version    int    `query:"version" required:"true" minimum:"1"`
}

type AddWindowInput struct {
	YearID string `path:"yearId" format:"uuid"`
	Body   struct {
		Version    int    `json:"version" minimum:"1" doc:"The year's version"`
		SemesterID string `json:"semesterId" format:"uuid"`
		Type       string `json:"type" enum:"course_registration,add_drop,lectures,ca_entry,exam_period,marks_deadline,deliberations,results_publication,resit_period,hall_application"`
		FacultyID  string `json:"facultyId,omitempty" format:"uuid" doc:"A Dean's override for this faculty or school; omit for the institution's window"`
		StartsOn   Date   `json:"startsOn" format:"date"`
		EndsOn     Date   `json:"endsOn" format:"date"`
	}
}

type ChangeWindowInput struct {
	YearID   string `path:"yearId" format:"uuid"`
	WindowID string `path:"windowId" format:"uuid"`
	Body     struct {
		Version  int    `json:"version" minimum:"1" doc:"The year's version"`
		StartsOn *Date  `json:"startsOn,omitempty" format:"date" doc:"Can't change once the window has opened"`
		EndsOn   *Date  `json:"endsOn,omitempty" format:"date"`
		Reason   string `json:"reason,omitempty" maxLength:"500" doc:"Required once the window has opened (BR-FND-006); kept in the audit log and sent with the notification"`
	}
}

type RemoveWindowInput struct {
	YearID   string `path:"yearId" format:"uuid"`
	WindowID string `path:"windowId" format:"uuid"`
	Version  int    `query:"version" required:"true" minimum:"1"`
}

type AddClosureInput struct {
	YearID string `path:"yearId" format:"uuid"`
	Body   struct {
		Version  int    `json:"version" minimum:"1" doc:"The year's version"`
		Kind     string `json:"kind" enum:"public_holiday,closure"`
		NameEN   string `json:"nameEn" minLength:"1" maxLength:"100" example:"National Day"`
		NameFR   string `json:"nameFr" minLength:"1" maxLength:"100" example:"Fête nationale"`
		StartsOn Date   `json:"startsOn" format:"date"`
		EndsOn   Date   `json:"endsOn" format:"date"`
	}
}

type RemoveClosureInput struct {
	YearID    string `path:"yearId" format:"uuid"`
	ClosureID string `path:"closureId" format:"uuid"`
	Version   int    `query:"version" required:"true" minimum:"1"`
}

type OpenWindowsInput struct {
	FacultyID string `query:"facultyId" format:"uuid" doc:"See the windows as this faculty does: its Dean's overrides replace the institution's windows"`
	Type      string `query:"type" enum:"course_registration,add_drop,lectures,ca_entry,exam_period,marks_deadline,deliberations,results_publication,resit_period,hall_application"`
}

type OpenWindowsOutput struct {
	Body struct {
		Today string           `json:"today" format:"date" doc:"Today in the institution's time zone"`
		Open  []CalendarWindow `json:"open"`
	}
}

// ---------- operations ----------

// RegisterCalendar adds the academic calendar operations (M01 C, A-05) to api.
func RegisterCalendar(api huma.API, adm *calendar.Service, read *calendar.Directory) {
	out := func(ctx context.Context, y calendar.Year) AcademicYear { return toYear(ctx, y, read.Today(ctx)) }
	reg := func(op huma.Operation) huma.Operation {
		op.Tags = []string{tagCalendar}
		return op
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "createAcademicYear", Method: http.MethodPost, Path: "/v1/academic-years",
		Summary: "Create a draft academic year, blank or copied from another year (Director of Academic Affairs)",
		Description: "A copy brings the semesters, windows (Dean overrides included) and closures, every date shifted by the " +
			"gap between the two start dates (US-M01-11). Check public holidays afterwards: they don't move by a fixed gap.",
		DefaultStatus: http.StatusCreated, Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}), func(ctx context.Context, in *CreateYearInput) (*CreateYearOutput, error) {
		var from *uuid.UUID
		if in.Body.CopyFromYearID != "" {
			id := uuid.MustParse(in.Body.CopyFromYearID)
			from = &id
		}
		y, err := adm.CreateYear(ctx, in.Body.Code, civil(in.Body.StartsOn), civil(in.Body.EndsOn), from)
		if err != nil {
			return nil, err
		}
		return &CreateYearOutput{Location: "/v1/academic-years/" + y.ID.String(), Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listAcademicYears", Method: http.MethodGet, Path: "/v1/academic-years",
		Summary: "List academic years, newest first (drafts only for the Director of Academic Affairs)",
		Errors:  []int{http.StatusUnauthorized},
	}), func(ctx context.Context, in *ListYearsInput) (*ListYearsOutput, error) {
		var st *calendar.YearStatus
		if in.Status != "" {
			s := calendar.YearStatus(in.Status)
			st = &s
		}
		ys, err := adm.ListYears(ctx, st)
		if err != nil {
			return nil, err
		}
		o := &ListYearsOutput{}
		o.Body.Items = make([]AcademicYear, 0, len(ys))
		for _, y := range ys {
			o.Body.Items = append(o.Body.Items, out(ctx, y))
		}
		return o, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getAcademicYear", Method: http.MethodGet, Path: "/v1/academic-years/{yearId}",
		Summary: "Get a whole calendar: semesters, windows with today's state, closures",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}), func(ctx context.Context, in *YearIDInput) (*AcademicYearOutput, error) {
		y, err := adm.GetYear(ctx, uuid.MustParse(in.YearID))
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateAcademicYear", Method: http.MethodPatch, Path: "/v1/academic-years/{yearId}",
		Summary: "Change a draft year's code or dates; its semesters and closures must still fit",
		Errors:  manageErrors,
	}), func(ctx context.Context, in *EditYearInput) (*AcademicYearOutput, error) {
		y, err := adm.EditYear(ctx, uuid.MustParse(in.YearID), in.Body.Version, in.Body.Code, civilp(in.Body.StartsOn), civilp(in.Body.EndsOn))
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteAcademicYear", Method: http.MethodDelete, Path: "/v1/academic-years/{yearId}",
		Summary: "Delete a draft year and everything in it", DefaultStatus: http.StatusNoContent, Errors: manageErrors,
	}), func(ctx context.Context, in *DeleteYearInput) (*struct{}, error) {
		return nil, adm.DeleteYear(ctx, uuid.MustParse(in.YearID), in.Version)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "publishAcademicYear", Method: http.MethodPost, Path: "/v1/academic-years/{yearId}/publish",
		Summary:     "Publish a draft year: everyone sees it and modules start using it",
		Description: "Needs at least one semester (`calendar.no_semesters`). Publishing notifies every active user.",
		Errors:      manageErrors,
	}), func(ctx context.Context, in *YearVersionInput) (*AcademicYearOutput, error) {
		y, err := adm.Publish(ctx, uuid.MustParse(in.YearID), in.Body.Version)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "closeAcademicYear", Method: http.MethodPost, Path: "/v1/academic-years/{yearId}/close",
		Summary: "Close a published year after its last day; it becomes read-only", Errors: manageErrors,
	}), func(ctx context.Context, in *YearVersionInput) (*AcademicYearOutput, error) {
		y, err := adm.Close(ctx, uuid.MustParse(in.YearID), in.Body.Version)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "addSemester", Method: http.MethodPost, Path: "/v1/academic-years/{yearId}/semesters",
		Summary: "Add a semester to a draft year: inside the year, overlapping no other (BR-FND-004)", Errors: manageErrors,
	}), func(ctx context.Context, in *AddSemesterInput) (*AcademicYearOutput, error) {
		y, err := adm.AddSemester(ctx, uuid.MustParse(in.YearID), in.Body.Version, semesterInput(in.Body))
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateSemester", Method: http.MethodPut, Path: "/v1/academic-years/{yearId}/semesters/{semesterId}",
		Summary: "Replace a semester of a draft year; its windows must still fit", Errors: manageErrors,
	}), func(ctx context.Context, in *UpdateSemesterInput) (*AcademicYearOutput, error) {
		y, err := adm.UpdateSemester(ctx, uuid.MustParse(in.YearID), uuid.MustParse(in.SemesterID), in.Body.Version, semesterInput(in.Body))
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "removeSemester", Method: http.MethodDelete, Path: "/v1/academic-years/{yearId}/semesters/{semesterId}",
		Summary: "Remove a semester (and its windows) from a draft year", Errors: manageErrors,
	}), func(ctx context.Context, in *RemoveSemesterInput) (*AcademicYearOutput, error) {
		y, err := adm.RemoveSemester(ctx, uuid.MustParse(in.YearID), uuid.MustParse(in.SemesterID), in.Version)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "addWindow", Method: http.MethodPost, Path: "/v1/academic-years/{yearId}/windows",
		Summary: "Add a window inside its semester (BR-FND-005)",
		Description: "The institution's window needs the Director of Academic Affairs. With `facultyId`, it is that faculty's " +
			"override, which its Dean can add; it replaces the institution's window of the same type for that faculty. " +
			"One of each per type and semester (`calendar.window_exists`).",
		Errors: manageErrors,
	}), func(ctx context.Context, in *AddWindowInput) (*AcademicYearOutput, error) {
		b := in.Body
		w := calendar.WindowInput{SemesterID: uuid.MustParse(b.SemesterID), Type: calendar.WindowType(b.Type),
			StartsOn: civil(b.StartsOn), EndsOn: civil(b.EndsOn)}
		if b.FacultyID != "" {
			id := uuid.MustParse(b.FacultyID)
			w.FacultyID = &id
		}
		y, err := adm.AddWindow(ctx, uuid.MustParse(in.YearID), b.Version, w)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "changeWindow", Method: http.MethodPatch, Path: "/v1/academic-years/{yearId}/windows/{windowId}",
		Summary: "Move a window's dates; extending one that has opened needs a reason (BR-FND-006)",
		Description: "Before it opens, both dates can move inside the semester. Once it has opened, the start is fixed " +
			"(`calendar.window_opened`), a reason is required (`calendar.reason_required`), the end can't be before today, " +
			"and the change is audited and announced to the people affected.",
		Errors: manageErrors,
	}), func(ctx context.Context, in *ChangeWindowInput) (*AcademicYearOutput, error) {
		b := in.Body
		y, err := adm.ChangeWindow(ctx, uuid.MustParse(in.YearID), uuid.MustParse(in.WindowID), b.Version,
			civilp(b.StartsOn), civilp(b.EndsOn), b.Reason)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "removeWindow", Method: http.MethodDelete, Path: "/v1/academic-years/{yearId}/windows/{windowId}",
		Summary: "Remove a window that hasn't opened yet", Errors: manageErrors,
	}), func(ctx context.Context, in *RemoveWindowInput) (*AcademicYearOutput, error) {
		y, err := adm.RemoveWindow(ctx, uuid.MustParse(in.YearID), uuid.MustParse(in.WindowID), in.Version)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "addClosure", Method: http.MethodPost, Path: "/v1/academic-years/{yearId}/closures",
		Summary: "Add a public holiday or university closure inside the year (US-M01-16)", Errors: manageErrors,
	}), func(ctx context.Context, in *AddClosureInput) (*AcademicYearOutput, error) {
		b := in.Body
		y, err := adm.AddClosure(ctx, uuid.MustParse(in.YearID), b.Version, calendar.ClosureInput{Kind: calendar.ClosureKind(b.Kind),
			NameEN: b.NameEN, NameFR: b.NameFR, StartsOn: civil(b.StartsOn), EndsOn: civil(b.EndsOn)})
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "removeClosure", Method: http.MethodDelete, Path: "/v1/academic-years/{yearId}/closures/{closureId}",
		Summary: "Remove a public holiday or closure", Errors: manageErrors,
	}), func(ctx context.Context, in *RemoveClosureInput) (*AcademicYearOutput, error) {
		y, err := adm.RemoveClosure(ctx, uuid.MustParse(in.YearID), uuid.MustParse(in.ClosureID), in.Version)
		if err != nil {
			return nil, err
		}
		return &AcademicYearOutput{Body: out(ctx, y)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listOpenWindows", Method: http.MethodGet, Path: "/v1/calendar/open-windows",
		Summary: "What is open today (anyone signed in, US-M01-15)",
		Description: "The windows open today in published years. With `facultyId`, as that faculty sees them. This is the " +
			"question other modules ask instead of storing their own dates.",
		Errors: []int{http.StatusUnauthorized},
	}), func(ctx context.Context, in *OpenWindowsInput) (*OpenWindowsOutput, error) {
		var t *calendar.WindowType
		if in.Type != "" {
			wt := calendar.WindowType(in.Type)
			t = &wt
		}
		var fac *uuid.UUID
		if in.FacultyID != "" {
			id := uuid.MustParse(in.FacultyID)
			fac = &id
		}
		ws, err := adm.OpenWindows(ctx, t, fac)
		if err != nil {
			return nil, err
		}
		today := read.Today(ctx)
		o := &OpenWindowsOutput{}
		o.Body.Today = today.Format(time.DateOnly)
		o.Body.Open = make([]CalendarWindow, 0, len(ws))
		for _, w := range ws {
			o.Body.Open = append(o.Body.Open, toWindow(w, today))
		}
		return o, nil
	})
}

// ---------- mapping ----------

func toYear(ctx context.Context, y calendar.Year, today time.Time) AcademicYear {
	locale := i18n.LocaleFrom(ctx)
	out := AcademicYear{ID: y.ID.String(), Code: y.Code, StartsOn: y.StartsOn.Format(time.DateOnly), EndsOn: y.EndsOn.Format(time.DateOnly),
		Status: string(y.Status), Version: y.Version, PublishedAt: utc(y.PublishedAt), ClosedAt: utc(y.ClosedAt),
		Semesters: make([]CalendarSemester, 0, len(y.Semesters)), Windows: make([]CalendarWindow, 0, len(y.Windows)),
		Closures: make([]CalendarClosure, 0, len(y.Closures))}
	for _, s := range y.Semesters {
		out.Semesters = append(out.Semesters, CalendarSemester{ID: s.ID.String(), Number: s.Number, Name: pick(locale, s.NameEN, s.NameFR),
			NameEN: s.NameEN, NameFR: s.NameFR, StartsOn: s.StartsOn.Format(time.DateOnly), EndsOn: s.EndsOn.Format(time.DateOnly)})
	}
	for _, w := range y.Windows {
		out.Windows = append(out.Windows, toWindow(w, today))
	}
	for _, c := range y.Closures {
		out.Closures = append(out.Closures, CalendarClosure{ID: c.ID.String(), Kind: string(c.Kind), Name: pick(locale, c.NameEN, c.NameFR),
			NameEN: c.NameEN, NameFR: c.NameFR, StartsOn: c.StartsOn.Format(time.DateOnly), EndsOn: c.EndsOn.Format(time.DateOnly)})
	}
	return out
}

func toWindow(w calendar.Window, today time.Time) CalendarWindow {
	out := CalendarWindow{ID: w.ID.String(), SemesterID: w.SemesterID.String(), Type: string(w.Type),
		StartsOn: w.StartsOn.Format(time.DateOnly), EndsOn: w.EndsOn.Format(time.DateOnly), State: string(w.StateOn(today))}
	if w.FacultyID != nil {
		out.FacultyID = w.FacultyID.String()
	}
	if w.OriginalEndsOn != nil {
		out.OriginalEndsOn = w.OriginalEndsOn.Format(time.DateOnly)
	}
	return out
}

func semesterInput(b SemesterBody) calendar.SemesterInput {
	return calendar.SemesterInput{Number: b.Number, NameEN: b.NameEN, NameFR: b.NameFR, StartsOn: civil(b.StartsOn), EndsOn: civil(b.EndsOn)}
}

// Date is a civil date on the wire: "2026-09-01", parsed to midnight UTC.
type Date struct{ time.Time }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return fmt.Errorf("expected a date like 2026-09-01, got %q", s)
	}
	d.Time = t
	return nil
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.Format(time.DateOnly)) }

func (Date) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString, Format: "date", Examples: []any{"2026-09-01"}}
}

func civil(d Date) time.Time { return d.Time }

func civilp(d *Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func pick(locale, en, fr string) string {
	if locale == "fr" {
		return fr
	}
	return en
}
