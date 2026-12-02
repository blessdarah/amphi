package assessmenthttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
)

const tagAppeals = "Grade appeals"

// ---------- wire types ----------

type AppealRights struct {
	Send    bool   `json:"send"`
	Decline bool   `json:"decline"`
	Assign  bool   `json:"assign"`
	Mark    bool   `json:"mark"`
	Uphold  bool   `json:"uphold"`
	Change  bool   `json:"change"`
	Why     string `json:"why,omitempty" enum:"own_script" doc:"Why deciding isn't yours: you marked the course (BR-ACCESS-001)"`
}

type AppealScript struct {
	CA      string `json:"ca" doc:"The CA that stands, out of the CA weight"`
	Exam    string `json:"exam,omitempty" doc:"The first exam mark; absent when absent or excused"`
	ExamMax string `json:"examMax"`
}

type Appeal struct {
	ID             string            `json:"id" format:"uuid"`
	Reference      string            `json:"reference" example:"APL-2027-000031"`
	Status         string            `json:"status" enum:"filed,at_dean,second_marking,upheld,changed,declined"`
	StudentID      string            `json:"studentId,omitempty" format:"uuid" doc:"Hidden from a blind second marker"`
	Matricule      string            `json:"matricule,omitempty"`
	Name           string            `json:"name,omitempty"`
	SemesterID     string            `json:"semesterId" format:"uuid"`
	FacultyID      string            `json:"facultyId" format:"uuid"`
	OfferingID     string            `json:"offeringId" format:"uuid"`
	CourseCode     string            `json:"courseCode"`
	CourseTitle    string            `json:"courseTitle"`
	PublishedTotal string            `json:"publishedTotal,omitempty" doc:"Out of 100, as published; hidden from a blind second marker"`
	PublishedGrade string            `json:"publishedGrade,omitempty" doc:"Hidden from a blind second marker"`
	Reason         string            `json:"reason,omitempty" doc:"The student's words; hidden from a blind second marker"`
	FiledBy        string            `json:"filedBy" format:"uuid"`
	FiledAt        time.Time         `json:"filedAt"`
	SentAt         *time.Time        `json:"sentAt,omitempty"`
	MarkerID       string            `json:"markerId,omitempty" format:"uuid"`
	MarkBy         string            `json:"markBy,omitempty" format:"date"`
	Blind          bool              `json:"blind"`
	MarkerNote     string            `json:"markerNote,omitempty"`
	SecondExam     string            `json:"secondExam,omitempty"`
	SecondTotal    string            `json:"secondTotal,omitempty" doc:"The CA that stands plus the second exam mark"`
	MarkedAt       *time.Time        `json:"markedAt,omitempty"`
	DecidedBy      string            `json:"decidedBy,omitempty" format:"uuid"`
	DecidedAt      *time.Time        `json:"decidedAt,omitempty"`
	NewTotal       string            `json:"newTotal,omitempty"`
	NewGrade       string            `json:"newGrade,omitempty"`
	Decision       string            `json:"decision,omitempty" doc:"Why it was upheld, changed or declined"`
	Script         *AppealScript     `json:"script,omitempty" doc:"Hidden from a blind second marker"`
	Names          map[string]string `json:"names,omitempty" doc:"Staff named on the appeal, by user id"`
	Rights         AppealRights      `json:"rights"`
	Version        int               `json:"version"`
}

type AppealOutput struct{ Body Appeal }

type AppealsInput struct {
	SemesterID string `query:"semesterId" format:"uuid"`
	Status     string `query:"status" enum:"filed,at_dean,second_marking,upheld,changed,declined"`
	Open       string `query:"open" enum:"true,false" doc:"true: in progress (filed, at_dean, second_marking); false: decided or declined"`
}

type AppealsOutput struct {
	Body struct {
		Items []Appeal `json:"items"`
	}
}

type FileAppealInput struct {
	Body struct {
		StudentID  string `json:"studentId" format:"uuid"`
		OfferingID string `json:"offeringId" format:"uuid" doc:"The published course appealed"`
		Reason     string `json:"reason" minLength:"1" maxLength:"2000" doc:"The student's words"`
	}
}

type AppealIDInput struct {
	AppealID string `path:"appealId" format:"uuid"`
}

type AppealVersionInput struct {
	AppealID string `path:"appealId" format:"uuid"`
	Body     struct {
		Version int `json:"version" minimum:"1"`
	}
}

type AppealReasonInput struct {
	AppealID string `path:"appealId" format:"uuid"`
	Body     struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason,omitempty" maxLength:"1000"`
	}
}

type AssignMarkerInput struct {
	AppealID string `path:"appealId" format:"uuid"`
	Body     struct {
		Version  int    `json:"version" minimum:"1"`
		MarkerID string `json:"markerId" format:"uuid" doc:"Active staff; never one of the course's markers (BR-ACCESS-001)"`
		MarkBy   string `json:"markBy" format:"date"`
		Blind    *bool  `json:"blind,omitempty" doc:"Hide the student and the first marks from the marker (default true)"`
		Note     string `json:"note,omitempty" maxLength:"1000"`
	}
}

type MarkAppealInput struct {
	AppealID string `path:"appealId" format:"uuid"`
	Body     struct {
		Version int    `json:"version" minimum:"1"`
		Exam    string `json:"exam" example:"38" doc:"The exam re-marked, out of the exam weight, to a tenth"`
	}
}

type ChangeGradeInput struct {
	AppealID string `path:"appealId" format:"uuid"`
	Body     struct {
		Version int    `json:"version" minimum:"1"`
		Total   string `json:"total" example:"56" doc:"The new course mark out of 100, to a tenth"`
		Reason  string `json:"reason" minLength:"1" maxLength:"1000" doc:"Goes in the grade change log"`
	}
}

type GradeChangeRow struct {
	ID          string    `json:"id" format:"uuid"`
	Kind        string    `json:"kind" enum:"changed,upheld,resit"`
	StudentID   string    `json:"studentId" format:"uuid"`
	Matricule   string    `json:"matricule"`
	Name        string    `json:"name"`
	OfferingID  string    `json:"offeringId" format:"uuid"`
	CourseCode  string    `json:"courseCode"`
	AppealID    string    `json:"appealId,omitempty" format:"uuid"`
	FromTotal   string    `json:"fromTotal"`
	FromGrade   string    `json:"fromGrade"`
	ToTotal     string    `json:"toTotal"`
	ToGrade     string    `json:"toGrade"`
	FromGPA     *float64  `json:"fromGpa,omitempty"`
	ToGPA       *float64  `json:"toGpa,omitempty"`
	FromOutcome string    `json:"fromOutcome"`
	ToOutcome   string    `json:"toOutcome"`
	Reason      string    `json:"reason"`
	DecidedBy   string    `json:"decidedBy" format:"uuid"`
	DecidedName string    `json:"decidedName"`
	DecidedAt   time.Time `json:"decidedAt"`
}

type GradeChangesInput struct {
	SemesterID string `query:"semesterId" required:"true" format:"uuid"`
}

type GradeChangesOutput struct {
	Body struct {
		Items []GradeChangeRow `json:"items"`
	}
}

// ---------- operations ----------

func appealsOp(o huma.Operation) huma.Operation {
	o = resultsOp(o)
	o.Tags = []string{tagAppeals}
	return o
}

// RegisterAppeals adds the grade appeal operations (M15, A-21) to api.
func RegisterAppeals(api huma.API, svc *results.Service) {
	huma.Register(api, appealsOp(huma.Operation{OperationID: "listAppeals", Method: http.MethodGet, Path: "/v1/appeals",
		Summary: "The grade appeals you read or second-mark, newest first, at most 500 (A-21)"}),
		func(ctx context.Context, in *AppealsInput) (*AppealsOutput, error) {
			var sem *uuid.UUID
			if in.SemesterID != "" {
				id := uuid.MustParse(in.SemesterID)
				sem = &id
			}
			var st *results.AppealStatus
			if in.Status != "" {
				s := results.AppealStatus(in.Status)
				st = &s
			}
			q := results.AppealQuery{Semester: sem, Status: st}
			if in.Open != "" {
				open := in.Open == "true"
				q.Open = &open
			}
			vs, err := svc.Appeals(ctx, q)
			if err != nil {
				return nil, err
			}
			out := &AppealsOutput{}
			out.Body.Items = make([]Appeal, 0, len(vs))
			for _, v := range vs {
				out.Body.Items = append(out.Body.Items, toAppeal(ctx, v))
			}
			return out, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "fileAppeal", Method: http.MethodPost, Path: "/v1/appeals", DefaultStatus: http.StatusCreated,
		Summary: "Record a student's appeal against a published course grade (the Registry)",
		Description: "`appeals.not_published` (404): no published grade for the student and course. `appeals.window_closed` (409): " +
			"more than 14 days after publication (BR-ASSESS-014). `appeals.already_open` (409): an appeal on the course is in progress. " +
			"`appeals.no_grade` (409): the course was deferred."}),
		func(ctx context.Context, in *FileAppealInput) (*AppealOutput, error) {
			v, err := svc.File(ctx, results.FileAppeal{Student: uuid.MustParse(in.Body.StudentID), Offering: uuid.MustParse(in.Body.OfferingID),
				Reason: in.Body.Reason})
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "getAppeal", Method: http.MethodGet, Path: "/v1/appeals/{appealId}",
		Summary: "A grade appeal with the student's marks and what you may do; blind to its second marker"}),
		func(ctx context.Context, in *AppealIDInput) (*AppealOutput, error) {
			v, err := svc.GetAppeal(ctx, uuid.MustParse(in.AppealID))
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "sendAppeal", Method: http.MethodPost, Path: "/v1/appeals/{appealId}/send",
		Summary: "Send a filed appeal to the Dean (the Registry)"}),
		func(ctx context.Context, in *AppealVersionInput) (*AppealOutput, error) {
			v, err := svc.Send(ctx, uuid.MustParse(in.AppealID), in.Body.Version)
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "declineAppeal", Method: http.MethodPost, Path: "/v1/appeals/{appealId}/decline",
		Summary: "Decline a filed appeal, with why (the Registry)", Description: "`appeals.decision_reason_required` (422)."}),
		func(ctx context.Context, in *AppealReasonInput) (*AppealOutput, error) {
			v, err := svc.Decline(ctx, uuid.MustParse(in.AppealID), in.Body.Version, in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "assignSecondMarker", Method: http.MethodPost, Path: "/v1/appeals/{appealId}/assign",
		Summary: "Ask a second marker to re-mark the exam by a date (the Dean)",
		Description: "`appeals.own_script` (403): the marker, or you, marked the course (BR-ACCESS-001). `appeals.marker_not_staff` " +
			"(422). Assigning again while one marks replaces them."}),
		func(ctx context.Context, in *AssignMarkerInput) (*AppealOutput, error) {
			by, err := time.Parse(time.DateOnly, in.Body.MarkBy)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("markBy: a date")
			}
			blind := in.Body.Blind == nil || *in.Body.Blind
			v, err := svc.Assign(ctx, uuid.MustParse(in.AppealID), in.Body.Version, results.AssignMarker{Marker: uuid.MustParse(in.Body.MarkerID),
				MarkBy: by, Blind: blind, Note: in.Body.Note})
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "markAppeal", Method: http.MethodPost, Path: "/v1/appeals/{appealId}/mark",
		Summary:     "Record the second marker's exam mark: the appeal goes back to the Dean",
		Description: "`appeals.not_marker` (403): only the second marker named on the appeal."}),
		func(ctx context.Context, in *MarkAppealInput) (*AppealOutput, error) {
			exam, ok := marks.ParseTenths(in.Body.Exam)
			if !ok {
				return nil, huma.Error422UnprocessableEntity("exam: a mark to a tenth")
			}
			v, err := svc.Mark(ctx, uuid.MustParse(in.AppealID), in.Body.Version, int(exam))
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "upholdGrade", Method: http.MethodPost, Path: "/v1/appeals/{appealId}/uphold",
		Summary: "Uphold the published grade (the Dean); the grade change log keeps it"}),
		func(ctx context.Context, in *AppealReasonInput) (*AppealOutput, error) {
			v, err := svc.Uphold(ctx, uuid.MustParse(in.AppealID), in.Body.Version, in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "changeGrade", Method: http.MethodPost, Path: "/v1/appeals/{appealId}/change",
		Summary: "Change the grade (the Dean): the student's published semester is recomputed and the change logged",
		Description: "The new mark is graded under the academic rules; the semester's GPA, credits and outcome follow, unless the " +
			"jury decided the outcome (BR-ASSESS-013). `appeals.same_total` (422). `appeals.no_rules` (409)."}),
		func(ctx context.Context, in *ChangeGradeInput) (*AppealOutput, error) {
			total, ok := marks.ParseTenths(in.Body.Total)
			if !ok {
				return nil, huma.Error422UnprocessableEntity("total: a mark to a tenth")
			}
			v, err := svc.Change(ctx, uuid.MustParse(in.AppealID), in.Body.Version, int(total), in.Body.Reason)
			if err != nil {
				return nil, err
			}
			return &AppealOutput{Body: toAppeal(ctx, v)}, nil
		})

	huma.Register(api, appealsOp(huma.Operation{OperationID: "listGradeChanges", Method: http.MethodGet, Path: "/v1/grade-changes",
		Summary: "A semester's grades changed or upheld after publication, newest first; entries are never edited"}),
		func(ctx context.Context, in *GradeChangesInput) (*GradeChangesOutput, error) {
			cs, err := svc.GradeChanges(ctx, uuid.MustParse(in.SemesterID))
			if err != nil {
				return nil, err
			}
			out := &GradeChangesOutput{}
			out.Body.Items = make([]GradeChangeRow, 0, len(cs))
			for _, c := range cs {
				r := GradeChangeRow{ID: c.ID.String(), Kind: c.Kind, StudentID: c.StudentID.String(), Matricule: c.Student.Matricule, Name: c.Student.Name,
					OfferingID: c.OfferingID.String(), CourseCode: c.CourseCode, FromTotal: tenths(c.FromTotal), FromGrade: c.FromGrade,
					ToTotal: tenths(c.ToTotal), ToGrade: c.ToGrade, FromGPA: c.FromGPA, ToGPA: c.ToGPA, FromOutcome: string(c.FromOutcome),
					ToOutcome: string(c.ToOutcome), Reason: c.Reason, DecidedBy: c.DecidedBy.String(), DecidedName: c.Decider, DecidedAt: c.DecidedAt}
				if c.AppealID != nil {
					r.AppealID = c.AppealID.String()
				}
				out.Body.Items = append(out.Body.Items, r)
			}
			return out, nil
		})
}

func toAppeal(ctx context.Context, v results.AppealView) Appeal {
	out := Appeal{ID: v.ID.String(), Reference: v.Reference, Status: string(v.Status), Matricule: v.Student.Matricule, Name: v.Student.Name,
		SemesterID: v.SemesterID.String(), FacultyID: v.FacultyID.String(), OfferingID: v.OfferingID.String(), CourseCode: v.CourseCode,
		CourseTitle: courseTitle(ctx, v.Course), PublishedGrade: v.PublishedGrade, Reason: v.Reason,
		FiledBy: v.FiledBy.String(), FiledAt: v.FiledAt, SentAt: v.SentAt, Blind: v.Blind, MarkerNote: v.MarkerNote, MarkedAt: v.MarkedAt,
		DecidedAt: v.DecidedAt, NewGrade: v.NewGrade, Decision: v.Decision, Version: v.Version,
		Rights: AppealRights{Send: v.Rights.Send, Decline: v.Rights.Decline, Assign: v.Rights.Assign, Mark: v.Rights.Mark,
			Uphold: v.Rights.Uphold, Change: v.Rights.Change, Why: v.Rights.Why}}
	if v.Student.ID != uuid.Nil {
		out.StudentID = v.Student.ID.String()
	}
	if !v.Blinded {
		out.PublishedTotal = tenths(v.PublishedTotal)
	}
	if v.MarkerID != nil {
		out.MarkerID = v.MarkerID.String()
	}
	if v.MarkBy != nil {
		out.MarkBy = v.MarkBy.Format(time.DateOnly)
	}
	if v.SecondExam != nil {
		out.SecondExam = tenths(*v.SecondExam)
	}
	if v.SecondTotal != nil {
		out.SecondTotal = tenths(*v.SecondTotal)
	}
	if v.DecidedBy != nil {
		out.DecidedBy = v.DecidedBy.String()
	}
	if v.NewTotal != nil {
		out.NewTotal = tenths(*v.NewTotal)
	}
	if v.Script != nil {
		s := &AppealScript{CA: tenths(v.Script.CA), ExamMax: tenths(v.Script.ExamMax)}
		if v.Script.Exam != nil {
			s.Exam = tenths(*v.Script.Exam)
		}
		out.Script = s
	}
	if len(v.Names) > 0 {
		out.Names = make(map[string]string, len(v.Names))
		for id, n := range v.Names {
			out.Names[id.String()] = n
		}
	}
	return out
}
