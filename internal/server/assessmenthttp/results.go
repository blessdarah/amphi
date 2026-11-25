package assessmenthttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/assessment/results"
)

const tagResults = "Deliberations"

// ---------- wire types ----------

type CohortCourse struct {
	OfferingID string `json:"offeringId" format:"uuid"`
	CourseCode string `json:"courseCode" example:"CSC301"`
	Group      string `json:"group" example:"G1"`
	Title      string `json:"title"`
	Credits    int    `json:"credits"`
	SheetID    string `json:"sheetId,omitempty" format:"uuid"`
	Status     string `json:"status" enum:"not_started,draft,at_hod,at_dean,approved" doc:"Where its marks sheet is"`
	Students   int    `json:"students" doc:"Of the cohort, registered on it"`
}

type Readiness struct {
	Ready    bool           `json:"ready" doc:"Every course's sheet is approved: a jury can sit (BR-ASSESS-012)"`
	Approved int            `json:"approved"`
	Courses  []CohortCourse `json:"courses"`
}

type CohortRow struct {
	ProgrammeID    string    `json:"programmeId" format:"uuid"`
	ProgrammeCode  string    `json:"programmeCode"`
	ProgrammeName  string    `json:"programmeName"`
	FacultyID      string    `json:"facultyId" format:"uuid"`
	Level          int       `json:"level"`
	Students       int       `json:"students" doc:"Registered for the semester"`
	Readiness      Readiness `json:"readiness"`
	DeliberationID string    `json:"deliberationId,omitempty" format:"uuid"`
	Status         string    `json:"status" enum:"not_ready,ready,open,signed,published"`
	CanConvene     bool      `json:"canConvene"`
}

type CohortsInput struct {
	SemesterID string `query:"semesterId" required:"true" format:"uuid"`
}

type CohortsOutput struct {
	Body struct {
		Items []CohortRow `json:"items"`
	}
}

type ResultCourse struct {
	OfferingID string   `json:"offeringId" format:"uuid"`
	CourseCode string   `json:"courseCode"`
	Credits    int      `json:"credits"`
	Total      string   `json:"total,omitempty" doc:"Out of 100, as approved on the sheet"`
	Grade      string   `json:"grade,omitempty" example:"B+"`
	Point      *float64 `json:"point,omitempty"`
	Outcome    string   `json:"outcome" enum:"passed,compensated,failed,deferred"`
	Resit      bool     `json:"resit,omitempty" doc:"The grade may be resat"`
}

type StudentResult struct {
	StudentID  string         `json:"studentId" format:"uuid"`
	Matricule  string         `json:"matricule"`
	Name       string         `json:"name"`
	Courses    []ResultCourse `json:"courses"`
	Attempted  int            `json:"attempted" doc:"Credits registered"`
	Earned     int            `json:"earned" doc:"Credits passed or compensated"`
	GPA        *float64       `json:"gpa,omitempty" doc:"Of the graded courses, rounded under the rules"`
	Proposal   string         `json:"proposal,omitempty" enum:"pass,compensated,resit,repeat,deferred" doc:"What the rules give"`
	Borderline []string       `json:"borderline,omitempty" doc:"near_pass, near_gpa, over_limit: why the jury should look first (while open)"`
	Outcome    string         `json:"outcome,omitempty" enum:"pass,compensated,resit,repeat,deferred" doc:"The jury's when it decided, else the proposal"`
	Reason     string         `json:"reason,omitempty" doc:"Why the jury set the outcome apart from the proposal (BR-ASSESS-013)"`
	DecidedBy  string         `json:"decidedBy,omitempty" format:"uuid"`
}

type JuryMember struct {
	UserID    string `json:"userId" format:"uuid"`
	President bool   `json:"president"`
}

type DeliberationRights struct {
	Decide  bool   `json:"decide" doc:"Set outcomes (a jury member, while open and the jury sits)"`
	Sign    bool   `json:"sign" doc:"Sign the minutes (the president, every sheet approved)"`
	Publish bool   `json:"publish"`
	Why     string `json:"why,omitempty" enum:"own_approval" doc:"Why you can't publish results you otherwise would: you approved one of the sheets (BR-ACCESS-002)"`
}

type Deliberation struct {
	ID            string             `json:"id" format:"uuid"`
	SemesterID    string             `json:"semesterId" format:"uuid"`
	ProgrammeID   string             `json:"programmeId" format:"uuid"`
	ProgrammeCode string             `json:"programmeCode"`
	ProgrammeName string             `json:"programmeName"`
	FacultyID     string             `json:"facultyId" format:"uuid"`
	Level         int                `json:"level"`
	Status        string             `json:"status" enum:"open,signed,published"`
	EndsOn        string             `json:"endsOn" format:"date" doc:"The jury's last day (BR-ACCESS-004)"`
	ConvenedBy    string             `json:"convenedBy" format:"uuid"`
	ConvenedAt    time.Time          `json:"convenedAt"`
	Members       []JuryMember       `json:"members"`
	Minutes       string             `json:"minutes,omitempty"`
	SignedAt      *time.Time         `json:"signedAt,omitempty"`
	PublishedAt   *time.Time         `json:"publishedAt,omitempty"`
	Readiness     Readiness          `json:"readiness"`
	Graded        bool               `json:"graded" doc:"Academic rules are in force for the semester's year (A-08)"`
	Students      []StudentResult    `json:"students" doc:"Live while open; as signed afterwards. By matricule"`
	Rights        DeliberationRights `json:"rights"`
	Version       int                `json:"version" doc:"Send it back with sign and publish"`
}

type DeliberationOutput struct{ Body Deliberation }

type DeliberationIDInput struct {
	DeliberationID string `path:"deliberationId" format:"uuid"`
}

type ConveneInput struct {
	Body struct {
		SemesterID  string   `json:"semesterId" format:"uuid"`
		ProgrammeID string   `json:"programmeId" format:"uuid"`
		Level       int      `json:"level" minimum:"1" maximum:"900" example:"300"`
		President   string   `json:"president" format:"uuid" doc:"A user: an active staff account"`
		Members     []string `json:"members,omitempty" maxItems:"14" doc:"Users besides the president"`
		EndsOn      string   `json:"endsOn" format:"date" doc:"The jury's last day: after today"`
	}
}

type DecideInput struct {
	DeliberationID string `path:"deliberationId" format:"uuid"`
	Body           struct {
		StudentID string `json:"studentId" format:"uuid"`
		Outcome   string `json:"outcome" enum:"pass,compensated,resit,repeat,deferred" doc:"The proposal clears the jury's decision"`
		Reason    string `json:"reason,omitempty" maxLength:"1000" doc:"Required for any outcome but the proposal (BR-ASSESS-013)"`
	}
}

type SignInput struct {
	DeliberationID string `path:"deliberationId" format:"uuid"`
	Body           struct {
		Version int    `json:"version" minimum:"1"`
		Minutes string `json:"minutes,omitempty" maxLength:"5000" doc:"The president's notes, signed with the results"`
	}
}

type PublishInput struct {
	DeliberationID string `path:"deliberationId" format:"uuid"`
	Body           struct {
		Version int `json:"version" minimum:"1"`
	}
}

// ---------- operations ----------

func resultsOp(o huma.Operation) huma.Operation {
	o.Metadata = map[string]any{"module": "M15"}
	o.Tags = []string{tagResults}
	o.Errors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	if o.Method == http.MethodPost && o.DefaultStatus == 0 {
		o.DefaultStatus = http.StatusOK
	}
	return o
}

// RegisterResults adds the deliberation operations (M15, A-20) to api.
func RegisterResults(api huma.API, svc *results.Service) {
	huma.Register(api, resultsOp(huma.Operation{OperationID: "listCohorts", Method: http.MethodGet, Path: "/v1/cohorts",
		Summary: "A semester's cohorts you read or sit a jury for, with where their marks are and their deliberation (A-20)"}),
		func(ctx context.Context, in *CohortsInput) (*CohortsOutput, error) {
			bs, err := svc.Cohorts(ctx, uuid.MustParse(in.SemesterID))
			if err != nil {
				return nil, err
			}
			out := &CohortsOutput{}
			out.Body.Items = make([]CohortRow, 0, len(bs))
			for _, b := range bs {
				r := CohortRow{ProgrammeID: b.ProgrammeID.String(), ProgrammeCode: b.Programme.Code, ProgrammeName: programmeName(ctx, b.Programme),
					FacultyID: b.FacultyID.String(), Level: b.Level, Students: b.Students, Readiness: toReadiness(ctx, b.Readiness),
					Status: "not_ready", CanConvene: b.CanConvene}
				if b.Readiness.Ready() {
					r.Status = "ready"
				}
				if b.Deliberation != nil {
					r.DeliberationID, r.Status = b.Deliberation.ID.String(), string(b.Deliberation.Status)
				}
				out.Body.Items = append(out.Body.Items, r)
			}
			return out, nil
		})

	huma.Register(api, resultsOp(huma.Operation{OperationID: "conveneDeliberation", Method: http.MethodPost, Path: "/v1/deliberations",
		DefaultStatus: http.StatusCreated,
		Summary:       "Convene a cohort's jury (the Dean), once every one of its marks sheets is approved",
		Description: "`results.sheets_not_approved` (409, params.approved, params.courses): BR-ASSESS-012. `results.no_rules` (409): " +
			"no academic rules in force for the semester's year. `results.already_convened` (409). `results.unknown_member` (422): " +
			"not an active staff account. Membership ends after endsOn (BR-ACCESS-004)."}),
		func(ctx context.Context, in *ConveneInput) (*DeliberationOutput, error) {
			ends, err := time.Parse(time.DateOnly, in.Body.EndsOn)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("endsOn: a date")
			}
			c := results.Convene{Semester: uuid.MustParse(in.Body.SemesterID), Programme: uuid.MustParse(in.Body.ProgrammeID), Level: in.Body.Level,
				President: uuid.MustParse(in.Body.President), EndsOn: ends}
			for _, m := range in.Body.Members {
				id, err := uuid.Parse(m)
				if err != nil {
					return nil, huma.Error422UnprocessableEntity("members: user ids")
				}
				c.Members = append(c.Members, id)
			}
			v, err := svc.Convene(ctx, c)
			if err != nil {
				return nil, err
			}
			return &DeliberationOutput{Body: toDeliberation(ctx, v)}, nil
		})

	huma.Register(api, resultsOp(huma.Operation{OperationID: "getDeliberation", Method: http.MethodGet, Path: "/v1/deliberations/{deliberationId}",
		Summary: "A deliberation sheet: each student's courses, GPA, credits, the proposal and the jury's outcome"}),
		func(ctx context.Context, in *DeliberationIDInput) (*DeliberationOutput, error) {
			v, err := svc.Get(ctx, uuid.MustParse(in.DeliberationID))
			if err != nil {
				return nil, err
			}
			return &DeliberationOutput{Body: toDeliberation(ctx, v)}, nil
		})

	huma.Register(api, resultsOp(huma.Operation{OperationID: "decideResult", Method: http.MethodPost, Path: "/v1/deliberations/{deliberationId}/decisions",
		Summary: "Set one student's outcome (a jury member, while open)",
		Description: "Marks never change here (BR-ASSESS-013): only the outcome, with a reason when it differs from the proposal. " +
			"`results.not_jury` (403): not on the jury, or its membership ended. No version: members decide at the same time."}),
		func(ctx context.Context, in *DecideInput) (*DeliberationOutput, error) {
			v, err := svc.Decide(ctx, uuid.MustParse(in.DeliberationID), uuid.MustParse(in.Body.StudentID), results.Outcome(in.Body.Outcome), in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &DeliberationOutput{Body: toDeliberation(ctx, v)}, nil
		})

	huma.Register(api, resultsOp(huma.Operation{OperationID: "signDeliberation", Method: http.MethodPost, Path: "/v1/deliberations/{deliberationId}/sign",
		Summary:     "Sign the minutes (the president): the results are frozen for the Registrar",
		Description: "`results.not_president` (403). `results.sheets_not_approved` (409): a sheet was reopened since the jury sat."}),
		func(ctx context.Context, in *SignInput) (*DeliberationOutput, error) {
			v, err := svc.Sign(ctx, uuid.MustParse(in.DeliberationID), in.Body.Version, in.Body.Minutes)
			if err != nil {
				return nil, err
			}
			return &DeliberationOutput{Body: toDeliberation(ctx, v)}, nil
		})

	huma.Register(api, resultsOp(huma.Operation{OperationID: "publishResults", Method: http.MethodPost, Path: "/v1/deliberations/{deliberationId}/publish",
		Summary: "Publish signed results to the students (the Registrar)",
		Description: "`results.own_approval` (403): you approved one of the sheets (BR-ACCESS-002). Each student is notified " +
			"that their results are out, never what they are (BR-ACCESS-007)."}),
		func(ctx context.Context, in *PublishInput) (*DeliberationOutput, error) {
			v, err := svc.Publish(ctx, uuid.MustParse(in.DeliberationID), in.Body.Version)
			if err != nil {
				return nil, err
			}
			return &DeliberationOutput{Body: toDeliberation(ctx, v)}, nil
		})
}

func toReadiness(ctx context.Context, r results.Readiness) Readiness {
	out := Readiness{Ready: r.Ready(), Approved: r.Approved, Courses: make([]CohortCourse, 0, len(r.Courses))}
	for _, c := range r.Courses {
		cc := CohortCourse{OfferingID: c.OfferingID.String(), CourseCode: c.CourseCode, Group: c.Group, Title: courseTitle(ctx, c.Course),
			Credits: c.Credits, Status: c.Status, Students: c.Students}
		if c.SheetID != uuid.Nil {
			cc.SheetID = c.SheetID.String()
		}
		out.Courses = append(out.Courses, cc)
	}
	return out
}

func toDeliberation(ctx context.Context, v results.View) Deliberation {
	out := Deliberation{ID: v.ID.String(), SemesterID: v.SemesterID.String(), ProgrammeID: v.ProgrammeID.String(), ProgrammeCode: v.Programme.Code,
		ProgrammeName: programmeName(ctx, v.Programme), FacultyID: v.FacultyID.String(), Level: v.Level, Status: string(v.Status),
		EndsOn: v.EndsOn.Format(time.DateOnly), ConvenedBy: v.ConvenedBy.String(), ConvenedAt: v.ConvenedAt, Minutes: v.Minutes,
		SignedAt: v.SignedAt, PublishedAt: v.PublishedAt, Readiness: toReadiness(ctx, v.Readiness), Graded: v.Graded,
		Members: make([]JuryMember, 0, len(v.Members)), Students: make([]StudentResult, 0, len(v.Students)), Version: v.Version,
		Rights: DeliberationRights{Decide: v.Rights.Decide, Sign: v.Rights.Sign, Publish: v.Rights.Publish, Why: v.Rights.Why}}
	for _, m := range v.Members {
		out.Members = append(out.Members, JuryMember{UserID: m.UserID.String(), President: m.President})
	}
	for _, r := range v.Students {
		sr := StudentResult{StudentID: r.ID.String(), Matricule: r.Matricule, Name: r.Name, Courses: make([]ResultCourse, 0, len(r.Courses)),
			Attempted: r.Attempted, Earned: r.Earned, GPA: r.GPA, Proposal: string(r.Proposal), Borderline: r.Borderline,
			Outcome: string(r.Outcome), Reason: r.Reason}
		if r.DecidedBy != nil {
			sr.DecidedBy = r.DecidedBy.String()
		}
		for _, c := range r.Courses {
			rc := ResultCourse{OfferingID: c.OfferingID.String(), CourseCode: c.CourseCode, Credits: c.Credits, Grade: c.Letter, Point: c.Point,
				Outcome: c.Outcome, Resit: c.Resit}
			if c.Total != nil {
				rc.Total = tenths(*c.Total)
			}
			sr.Courses = append(sr.Courses, rc)
		}
		out.Students = append(out.Students, sr)
	}
	return out
}

// tenths writes a mark kept in tenths: 755 → "75.5", 750 → "75".
func tenths(t int) string { return marksTenths(t) }

func programmeName(ctx context.Context, p results.Programme) string {
	if lang(ctx) == "fr" && p.NameFR != "" {
		return p.NameFR
	}
	return p.NameEN
}

func courseTitle(ctx context.Context, c results.Course) string {
	if lang(ctx) == "fr" && c.TitleFR != "" {
		return c.TitleFR
	}
	return c.TitleEN
}
