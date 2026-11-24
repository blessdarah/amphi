package lifecyclehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/lifecycle/registration"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type PeriodWire struct {
	StartsOn string `json:"startsOn" format:"date"`
	EndsOn   string `json:"endsOn" format:"date"`
}

type SemesterWire struct {
	ID           string      `json:"id" format:"uuid"`
	Name         string      `json:"name"`
	Number       int         `json:"number"`
	YearCode     string      `json:"yearCode" example:"2026/27"`
	Registration *PeriodWire `json:"registration,omitempty" doc:"The registration window as the student's faculty sees it"`
	AddDrop      *PeriodWire `json:"addDrop,omitempty"`
}

type LineWire struct {
	OfferingID string     `json:"offeringId" format:"uuid"`
	CourseID   string     `json:"courseId" format:"uuid"`
	CourseCode string     `json:"courseCode,omitempty"`
	Title      string     `json:"title,omitempty"`
	Group      string     `json:"group,omitempty"`
	Credits    int        `json:"credits"`
	Kind       string     `json:"kind" enum:"required,carry_over,elective"`
	Locked     bool       `json:"locked" doc:"Required and carry-over courses: the group can change, the course can't go"`
	Slots      []SlotWire `json:"slots"`
	Open       bool       `json:"open" doc:"False: the offering was withdrawn since; submit will refuse it"`
}

type ChangeWire struct {
	Added        []string  `json:"added"`
	Dropped      []string  `json:"dropped"`
	CreditsAfter int       `json:"creditsAfter"`
	ChangedAt    time.Time `json:"changedAt"`
}

type RegistrationWire struct {
	ID           string     `json:"id" format:"uuid"`
	Status       string     `json:"status" enum:"draft,registered"`
	Reference    string     `json:"reference,omitempty" example:"REG-2026S1-000412"`
	RegisteredAt *time.Time `json:"registeredAt,omitempty"`
	CreditMin    int        `json:"creditMin"`
	CreditMax    int        `json:"creditMax"`
	Version      int        `json:"version"`
}

type MyRegistrationWire struct {
	Semester        SemesterWire      `json:"semester"`
	Phase           string            `json:"phase" enum:"not_yet,registration,between,add_drop,closed"`
	Registration    *RegistrationWire `json:"registration,omitempty" doc:"Opened on the first visit while the window is open"`
	Lines           []LineWire        `json:"lines"`
	TotalCredits    int               `json:"totalCredits"`
	MissingRequired []string          `json:"missingRequired" doc:"Required courses with no approved offering yet"`
	Eligibility     Eligibility       `json:"eligibility" doc:"The gates of the next step: submit, or add/drop once registered"`
	Changes         []ChangeWire      `json:"changes"`
	LateUntil       *string           `json:"lateUntil,omitempty" format:"date" doc:"An approved late registration runs until this day"`
}

type MyRegistrationOutput struct{ Body MyRegistrationWire }

type SnapshotOfferingWire struct {
	OfferingWire
	Kind string `json:"kind" enum:"required,carry_over,elective"`
}

type SnapshotOutput struct {
	Body struct {
		Semester  SemesterWire           `json:"semester"`
		CreditMin int                    `json:"creditMin"`
		CreditMax int                    `json:"creditMax"`
		Offerings []SnapshotOfferingWire `json:"offerings"`
	}
}

type RegistrationIDInput struct {
	RegistrationID string `path:"registrationId" format:"uuid"`
}

type AddLineInput struct {
	RegistrationID string `path:"registrationId" format:"uuid"`
	Body           struct {
		OfferingID string `json:"offeringId" format:"uuid" doc:"Another group of a course already there replaces it"`
		Version    int    `json:"version" minimum:"1"`
	}
}

type RemoveLineInput struct {
	RegistrationID string `path:"registrationId" format:"uuid"`
	OfferingID     string `path:"offeringId" format:"uuid"`
	Version        int    `query:"version" required:"true" minimum:"1"`
}

type SubmitRegistrationInput struct {
	RegistrationID string `path:"registrationId" format:"uuid"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"8" maxLength:"128"`
	Body           struct {
		Version int `json:"version" minimum:"1"`
	}
}

type ChangeRegistrationInput struct {
	RegistrationID string `path:"registrationId" format:"uuid"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"8" maxLength:"128"`
	Body           struct {
		Add     []string `json:"add,omitempty" maxItems:"20" doc:"Offering ids"`
		Drop    []string `json:"drop,omitempty" maxItems:"20" doc:"Offering ids on the registration"`
		Version int      `json:"version" minimum:"1"`
	}
}

type ExceptionWire struct {
	ID           string          `json:"id" format:"uuid"`
	Kind         string          `json:"kind" enum:"late,over_credit"`
	Status       string          `json:"status" enum:"pending,approved,refused"`
	Reason       string          `json:"reason"`
	Credits      *int            `json:"credits,omitempty" doc:"Over-credit: the maximum asked for"`
	UntilOn      *string         `json:"untilOn,omitempty" format:"date" doc:"Late registration: the last day"`
	RequestedAt  time.Time       `json:"requestedAt"`
	DecidedAt    *time.Time      `json:"decidedAt,omitempty"`
	DecisionNote string          `json:"decisionNote,omitempty"`
	Student      *StudentRowWire `json:"student,omitempty"`
	Version      int             `json:"version"`
}

type ExceptionOutput struct{ Body ExceptionWire }

type ExceptionsOutput struct {
	Body struct {
		Items []ExceptionWire `json:"items"`
	}
}

type RequestExceptionInput struct {
	Body struct {
		Kind    string `json:"kind" enum:"late,over_credit"`
		Reason  string `json:"reason" minLength:"5" maxLength:"1000"`
		Credits *int   `json:"credits,omitempty" minimum:"1" maximum:"60" doc:"Over-credit: the maximum asked for"`
	}
}

type BoardRowWire struct {
	ProgrammeID   string `json:"programmeId" format:"uuid"`
	ProgrammeCode string `json:"programmeCode"`
	DepartmentID  string `json:"departmentId" format:"uuid"`
	FacultyID     string `json:"facultyId" format:"uuid"`
	Level         int    `json:"level"`
	Enrolled      int    `json:"enrolled"`
	Registered    int    `json:"registered"`
	Draft         int    `json:"draft" doc:"Started, not submitted"`
	NotStarted    int    `json:"notStarted"`
}

type BoardOutput struct {
	Body struct {
		Semester SemesterWire   `json:"semester"`
		Phase    string         `json:"phase" enum:"not_yet,registration,between,add_drop,closed"`
		Rows     []BoardRowWire `json:"rows"`
		Totals   BoardRowWire   `json:"totals"`
		Pending  map[string]int `json:"pending" doc:"Exceptions waiting for a decision, by kind"`
	}
}

type SemesterIDInput struct {
	SemesterID string `path:"semesterId" format:"uuid"`
}

type NotRegisteredInput struct {
	SemesterID  string `path:"semesterId" format:"uuid"`
	ProgrammeID string `query:"programmeId" format:"uuid" required:"true"`
	Level       int    `query:"level" minimum:"0" doc:"100, 200 …; 0: every level"`
}

type NotRegisteredWire struct {
	StudentRowWire
	Started bool          `json:"started" doc:"A draft exists"`
	Blocked []apperr.Gate `json:"blocked" doc:"What stops this student submitting today"`
}

type NotRegisteredOutput struct {
	Body struct {
		Items []NotRegisteredWire `json:"items"`
	}
}

type ListExceptionsInput struct {
	SemesterID string `path:"semesterId" format:"uuid"`
	Kind       string `query:"kind" enum:"late,over_credit"`
	Status     string `query:"status" enum:"pending,approved,refused"`
}

type DecideExceptionInput struct {
	ExceptionID string `path:"exceptionId" format:"uuid"`
	Body        struct {
		Version int     `json:"version" minimum:"1"`
		Approve bool    `json:"approve"`
		Note    string  `json:"note,omitempty" maxLength:"1000" doc:"Required when refusing; the student reads it"`
		UntilOn *string `json:"untilOn,omitempty" format:"date" doc:"Late registration: the last day the student may register"`
	}
}

// ---------- mapping ----------

func toPeriod(p *registration.Period) *PeriodWire {
	if p == nil {
		return nil
	}
	return &PeriodWire{StartsOn: p.StartsOn.Format(time.DateOnly), EndsOn: p.EndsOn.Format(time.DateOnly)}
}

func toSemester(ctx context.Context, s registration.Semester) SemesterWire {
	return SemesterWire{ID: s.ID.String(), Name: s.Name(i18n.LocaleFrom(ctx)), Number: s.Number, YearCode: s.YearCode,
		Registration: toPeriod(s.Registration), AddDrop: toPeriod(s.AddDrop)}
}

func ids(list []uuid.UUID) []string {
	out := make([]string, 0, len(list))
	for _, id := range list {
		out = append(out, id.String())
	}
	return out
}

func parseIDs(list []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(list))
	for _, s := range list {
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		} else {
			out = append(out, uuid.Nil) // refused as not open
		}
	}
	return out
}

func toMine(ctx context.Context, v registration.MyView) MyRegistrationWire {
	locale := i18n.LocaleFrom(ctx)
	w := MyRegistrationWire{Semester: toSemester(ctx, v.Semester), Phase: string(v.Phase), Lines: []LineWire{}, TotalCredits: v.Total,
		MissingRequired: v.MissingRequired, Eligibility: Eligibility{Allowed: v.Eligibility.Allowed, Blocked: v.Eligibility.Blocked},
		Changes: []ChangeWire{}, LateUntil: dateStr(v.LateUntil)}
	if w.Eligibility.Blocked == nil {
		w.Eligibility.Blocked = []apperr.Gate{}
	}
	if r := v.Registration; r != nil {
		w.Registration = &RegistrationWire{ID: r.ID.String(), Status: string(r.Status), Reference: r.Reference,
			RegisteredAt: r.RegisteredAt, CreditMin: r.Credits.Min, CreditMax: r.Credits.Max, Version: r.Version}
	}
	for _, l := range v.Lines {
		lw := LineWire{OfferingID: l.OfferingID.String(), CourseID: l.CourseID.String(), Credits: l.Credits, Kind: string(l.Kind),
			Locked: l.Locked, Slots: []SlotWire{}}
		if o := l.Offering; o != nil {
			lw.CourseCode, lw.Title, lw.Group, lw.Slots = o.CourseCode, o.Title(locale), o.Group, toSlots(o.Slots)
			lw.Open = o.Status == registration.OfferingApproved
		}
		w.Lines = append(w.Lines, lw)
	}
	for _, c := range v.Changes {
		w.Changes = append(w.Changes, ChangeWire{Added: ids(c.Added), Dropped: ids(c.Dropped), CreditsAfter: c.CreditsAfter, ChangedAt: c.ChangedAt})
	}
	return w
}

func toException(e registration.Exception, student *registration.StudentRow) ExceptionWire {
	w := ExceptionWire{ID: e.ID.String(), Kind: string(e.Kind), Status: string(e.Status), Reason: e.Reason, Credits: e.Credits,
		UntilOn: dateStr(e.UntilOn), RequestedAt: e.RequestedAt, DecidedAt: e.DecidedAt, DecisionNote: e.DecisionNote, Version: e.Version}
	if student != nil {
		r := toStudentRow(*student)
		w.Student = &r
	}
	return w
}

func toBoardRow(r registration.BoardRow) BoardRowWire {
	w := BoardRowWire{ProgrammeCode: r.ProgrammeCode, Level: r.Level, Enrolled: r.Enrolled, Registered: r.Registered,
		Draft: r.Draft, NotStarted: r.NotStarted}
	if r.ProgrammeID != uuid.Nil {
		w.ProgrammeID, w.DepartmentID, w.FacultyID = r.ProgrammeID.String(), r.DepartmentID.String(), r.FacultyID.String()
	}
	return w
}

// RegisterRegistration adds S-10 and S-11 (a student's registration and add/drop) and A-17
// (the window's board and exceptions).
func RegisterRegistration(api huma.API, s *registration.Service) {
	mine := func(ctx context.Context, v registration.MyView, err error) (*MyRegistrationOutput, error) {
		if err != nil {
			return nil, err
		}
		return &MyRegistrationOutput{Body: toMine(ctx, v)}, nil
	}

	get := m07("getMyRegistration", http.MethodGet, "/v1/me/registration", tagRegistration, "My registration for the semester (S-10)")
	get.Description = "On the first visit while the registration window is open (or a late registration runs), this opens the draft " +
		"with the required courses already in and locked. Later visits add required courses approved since."
	huma.Register(api, get, func(ctx context.Context, _ *struct{}) (*MyRegistrationOutput, error) {
		v, err := s.MyRegistration(ctx)
		return mine(ctx, v, err)
	})

	huma.Register(api, m07("getMyRegistrationSnapshot", http.MethodGet, "/v1/me/registration/snapshot", tagRegistration,
		"What I may register: approved offerings of my curriculum courses, slots, seats, credit range (ADR-009)"),
		func(ctx context.Context, _ *struct{}) (*SnapshotOutput, error) {
			snap, err := s.MySnapshot(ctx)
			if err != nil {
				return nil, err
			}
			out := &SnapshotOutput{}
			out.Body.Semester, out.Body.CreditMin, out.Body.CreditMax = toSemester(ctx, snap.Semester), snap.Credits.Min, snap.Credits.Max
			out.Body.Offerings = make([]SnapshotOfferingWire, 0, len(snap.Offerings))
			for _, o := range snap.Offerings {
				out.Body.Offerings = append(out.Body.Offerings, SnapshotOfferingWire{OfferingWire: toOffering(ctx, o.Offering, o.Lecturers),
					Kind: string(o.Kind)})
			}
			return out, nil
		})

	huma.Register(api, m07("addRegistrationLine", http.MethodPost, "/v1/me/registrations/{registrationId}/lines", tagRegistration,
		"Add a course to my draft, or switch the group of one already there (S-10)"),
		func(ctx context.Context, in *AddLineInput) (*MyRegistrationOutput, error) {
			v, err := s.AddLine(ctx, must(in.RegistrationID), must(in.Body.OfferingID), in.Body.Version)
			return mine(ctx, v, err)
		})

	huma.Register(api, m07("removeRegistrationLine", http.MethodDelete, "/v1/me/registrations/{registrationId}/lines/{offeringId}",
		tagRegistration, "Take an elective off my draft (S-10)"),
		func(ctx context.Context, in *RemoveLineInput) (*MyRegistrationOutput, error) {
			v, err := s.RemoveLine(ctx, must(in.RegistrationID), must(in.OfferingID), in.Version)
			return mine(ctx, v, err)
		})

	submit := m07("submitRegistration", http.MethodPost, "/v1/me/registrations/{registrationId}/submit", tagRegistration,
		"Submit my registration: final, no approval (S-10, BR-LIFE-005)")
	submit.Description = "Checks the gates (window, enrolment, hold), the version, every course again, the credit range, and takes a seat " +
		"on each offering, in one transaction. 409 gate.blocked or 422 with the reason keeps the draft. The same Idempotency-Key " +
		"returns the registration without submitting twice."
	huma.Register(api, submit, func(ctx context.Context, in *SubmitRegistrationInput) (*MyRegistrationOutput, error) {
		v, err := s.Submit(ctx, must(in.RegistrationID), in.Body.Version, in.IdempotencyKey)
		return mine(ctx, v, err)
	})

	change := m07("changeRegistration", http.MethodPost, "/v1/me/registrations/{registrationId}/changes", tagRegistration,
		"Add and drop courses during add/drop (S-11)")
	change.Description = "The resulting set must pass every check. Required courses and carry-overs can't be dropped, but their group " +
		"can change (drop one group and add another of the same course in one change)."
	huma.Register(api, change, func(ctx context.Context, in *ChangeRegistrationInput) (*MyRegistrationOutput, error) {
		v, err := s.AddDrop(ctx, must(in.RegistrationID), in.Body.Version,
			registration.AddDropInput{Add: parseIDs(in.Body.Add), Drop: parseIDs(in.Body.Drop)}, in.IdempotencyKey)
		return mine(ctx, v, err)
	})

	ask := m07("requestRegistrationException", http.MethodPost, "/v1/me/registration/exceptions", tagRegistrationWindow,
		"Ask to register late, or for more credits than the programme allows (A-17)")
	ask.DefaultStatus = http.StatusCreated
	huma.Register(api, ask, func(ctx context.Context, in *RequestExceptionInput) (*ExceptionOutput, error) {
		var e registration.Exception
		var err error
		if in.Body.Kind == string(registration.ExceptionLate) {
			e, err = s.RequestLate(ctx, in.Body.Reason)
		} else {
			if in.Body.Credits == nil {
				return nil, huma.Error422UnprocessableEntity("credits: required for over_credit")
			}
			e, err = s.RequestOverCredit(ctx, *in.Body.Credits, in.Body.Reason)
		}
		if err != nil {
			return nil, err
		}
		return &ExceptionOutput{Body: toException(e, nil)}, nil
	})

	huma.Register(api, m07("listMyRegistrationExceptions", http.MethodGet, "/v1/me/registration/exceptions", tagRegistrationWindow,
		"My late and over-credit requests for the semester"),
		func(ctx context.Context, _ *struct{}) (*ExceptionsOutput, error) {
			es, err := s.MyExceptions(ctx)
			if err != nil {
				return nil, err
			}
			out := &ExceptionsOutput{}
			out.Body.Items = make([]ExceptionWire, 0, len(es))
			for _, e := range es {
				out.Body.Items = append(out.Body.Items, toException(e, nil))
			}
			return out, nil
		})

	huma.Register(api, m07("getRegistrationProgress", http.MethodGet, "/v1/semesters/{semesterId}/registration/progress", tagRegistrationWindow,
		"The window's progress board by programme and level (A-17)"),
		func(ctx context.Context, in *SemesterIDInput) (*BoardOutput, error) {
			b, err := s.Progress(ctx, must(in.SemesterID))
			if err != nil {
				return nil, err
			}
			out := &BoardOutput{}
			out.Body.Semester, out.Body.Phase, out.Body.Totals = toSemester(ctx, b.Semester), string(b.Phase), toBoardRow(b.Totals)
			out.Body.Rows = make([]BoardRowWire, 0, len(b.Rows))
			for _, r := range b.Rows {
				out.Body.Rows = append(out.Body.Rows, toBoardRow(r))
			}
			out.Body.Pending = map[string]int{}
			for k, n := range b.Pending {
				out.Body.Pending[string(k)] = n
			}
			return out, nil
		})

	huma.Register(api, m07("listNotRegistered", http.MethodGet, "/v1/semesters/{semesterId}/registration/not-registered", tagRegistrationWindow,
		"A programme's enrolled students who haven't registered, and what blocks each (A-17)"),
		func(ctx context.Context, in *NotRegisteredInput) (*NotRegisteredOutput, error) {
			var level *int
			if in.Level > 0 {
				level = &in.Level
			}
			rows, err := s.NotRegistered(ctx, must(in.SemesterID), must(in.ProgrammeID), level)
			if err != nil {
				return nil, err
			}
			out := &NotRegisteredOutput{}
			out.Body.Items = make([]NotRegisteredWire, 0, len(rows))
			for _, r := range rows {
				blocked := r.Blocked
				if blocked == nil {
					blocked = []apperr.Gate{}
				}
				out.Body.Items = append(out.Body.Items, NotRegisteredWire{StudentRowWire: toStudentRow(r.StudentRow), Started: r.Started, Blocked: blocked})
			}
			return out, nil
		})

	huma.Register(api, m07("listRegistrationExceptions", http.MethodGet, "/v1/semesters/{semesterId}/registration/exceptions", tagRegistrationWindow,
		"The exceptions queue: late registrations (Registrar) and over-credit requests (HOD)"),
		func(ctx context.Context, in *ListExceptionsInput) (*ExceptionsOutput, error) {
			f := registration.ExceptionFilter{SemesterID: must(in.SemesterID)}
			if in.Kind != "" {
				k := registration.ExceptionKind(in.Kind)
				f.Kind = &k
			}
			if in.Status != "" {
				st := registration.ExceptionStatus(in.Status)
				f.Status = &st
			}
			vs, err := s.ListExceptions(ctx, f)
			if err != nil {
				return nil, err
			}
			out := &ExceptionsOutput{}
			out.Body.Items = make([]ExceptionWire, 0, len(vs))
			for _, v := range vs {
				out.Body.Items = append(out.Body.Items, toException(v.Exception, &v.Student))
			}
			return out, nil
		})

	huma.Register(api, m07("decideRegistrationException", http.MethodPost, "/v1/registration-exceptions/{exceptionId}/decision",
		tagRegistrationWindow, "Approve or refuse a late or over-credit request (A-17)"),
		func(ctx context.Context, in *DecideExceptionInput) (*ExceptionOutput, error) {
			until, err := optDate(in.Body.UntilOn)
			if err != nil {
				return nil, err
			}
			v, err := s.DecideException(ctx, must(in.ExceptionID), in.Body.Version,
				registration.DecideInput{Approve: in.Body.Approve, Note: in.Body.Note, UntilOn: until})
			if err != nil {
				return nil, err
			}
			return &ExceptionOutput{Body: toException(v.Exception, &v.Student)}, nil
		})
}
