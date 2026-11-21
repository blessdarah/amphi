package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/curriculum"
)

// ---------- wire types ----------

type CurriculumGroup struct {
	Code       string `json:"code" minLength:"1" maxLength:"12" example:"L2S1-A" doc:"Unique in the version; upper-cased"`
	Level      int    `json:"level" minimum:"1" maximum:"8" example:"2"`
	Semester   int    `json:"semester" minimum:"1" maximum:"2" example:"1"`
	Option     string `json:"option,omitempty" maxLength:"10" doc:"An option of the programme; empty: every student of the level"`
	NameEN     string `json:"nameEn" minLength:"1" maxLength:"200" example:"Group A electives"`
	NameFR     string `json:"nameFr" minLength:"1" maxLength:"200" example:"Options du groupe A"`
	MinCredits int    `json:"minCredits" minimum:"1" maximum:"60" example:"6" doc:"Students take at least this many credits from the group"`
}

type CurriculumEntry struct {
	CourseID   string `json:"courseId" format:"uuid"`
	CourseCode string `json:"courseCode" readOnly:"true" example:"CSC201" doc:"Copied from the course bank when saved"`
	Credits    int    `json:"credits" readOnly:"true" example:"6" doc:"Copied from the course bank when saved (BR-FND-013)"`
	Level      int    `json:"level" minimum:"1" maximum:"8" example:"2"`
	Semester   int    `json:"semester" minimum:"1" maximum:"2" example:"1"`
	Option     string `json:"option,omitempty" maxLength:"10" doc:"An option of the programme; empty: every student of the level"`
	Kind       string `json:"kind" enum:"core,elective"`
	Group      string `json:"group,omitempty" maxLength:"12" doc:"Elective courses: the code of a group of the same level, semester and option"`
}

type CurriculumEntryInput struct {
	CourseID string `json:"courseId" format:"uuid"`
	Level    int    `json:"level" minimum:"1" maximum:"8" example:"2"`
	Semester int    `json:"semester" minimum:"1" maximum:"2" example:"1"`
	Option   string `json:"option,omitempty" maxLength:"10" doc:"An option of the programme; empty: every student of the level"`
	Kind     string `json:"kind" enum:"core,elective"`
	Group    string `json:"group,omitempty" maxLength:"12" doc:"Elective courses only"`
}

type CurriculumDecision struct {
	Stage     string    `json:"stage" enum:"department,vice_dean,dean,senate,onboarding"`
	Outcome   string    `json:"outcome" enum:"submitted,forwarded,returned,approved"`
	By        string    `json:"by,omitempty" format:"uuid" doc:"The user who decided"`
	At        time.Time `json:"at"`
	Comment   string    `json:"comment,omitempty"`
	Reference string    `json:"reference,omitempty" doc:"Faculty board minute or senate resolution"`
}

type Curriculum struct {
	ID           string               `json:"id" format:"uuid"`
	ProgrammeID  string               `json:"programmeId" format:"uuid"`
	DepartmentID string               `json:"departmentId" format:"uuid" doc:"The programme's owning department"`
	Number       int                  `json:"number" example:"3" doc:"v1, v2 … per programme"`
	FromYear     int                  `json:"fromYear" example:"2027" doc:"First intake that follows it: 2027 = 2027/28"`
	Label        string               `json:"label" example:"v3 (2027)"`
	Notes        string               `json:"notes,omitempty"`
	Status       string               `json:"status" enum:"draft,at_vice_dean,at_dean,at_senate,returned,approved"`
	Phase        string               `json:"phase,omitempty" enum:"approved,active,superseded" doc:"Approved versions only: active is the one in force for this year's intake; approved is for a later intake"`
	WaitingOn    string               `json:"waitingOn,omitempty" enum:"vice_dean,dean,senate" doc:"In review: whose decision it waits on"`
	CopiedFrom   string               `json:"copiedFrom,omitempty" format:"uuid"`
	SubmittedBy  string               `json:"submittedBy,omitempty" format:"uuid" doc:"Can't decide it at any stage"`
	SubmittedAt  *time.Time           `json:"submittedAt,omitempty"`
	ApprovedAt   *time.Time           `json:"approvedAt,omitempty"`
	Groups       []CurriculumGroup    `json:"groups" doc:"Empty in lists"`
	Entries      []CurriculumEntry    `json:"entries" doc:"Empty in lists"`
	Decisions    []CurriculumDecision `json:"decisions" doc:"Approval history, oldest first. Empty in lists"`
	Version      int                  `json:"version" doc:"Send this back with every change"`
	CreatedAt    time.Time            `json:"createdAt"`
	UpdatedAt    time.Time            `json:"updatedAt"`
}

type CurriculumOutput struct{ Body Curriculum }

type CurriculumIDInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
}

type CreateCurriculumInput struct {
	Body struct {
		ProgrammeID string `json:"programmeId" format:"uuid" doc:"A draft or active programme"`
		FromYear    int    `json:"fromYear" minimum:"2000" maximum:"2100" example:"2027" doc:"First intake: 2027 = 2027/28; one version per intake year"`
		Notes       string `json:"notes,omitempty" maxLength:"2000"`
		CopyFrom    string `json:"copyFrom,omitempty" format:"uuid" doc:"Start from another version of the same programme; blank otherwise"`
	}
}

type CreateCurriculumOutput struct {
	Location string `header:"Location"`
	Body     Curriculum
}

type ListCurriculaInput struct {
	ProgrammeID  string `query:"programmeId" format:"uuid"`
	DepartmentID string `query:"departmentId" format:"uuid"`
	Status       string `query:"status" enum:"draft,at_vice_dean,at_dean,at_senate,returned,approved" doc:"e.g. at_dean: what waits on the Dean"`
	Limit        int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After        string `query:"after" format:"uuid" doc:"nextAfter from the previous page"`
}

type CurriculumPage struct {
	Items     []Curriculum `json:"items" doc:"Newest first"`
	NextAfter string       `json:"nextAfter,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListCurriculaOutput struct{ Body CurriculumPage }

type UpdateCurriculumInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
	Body         struct {
		Version  int     `json:"version" minimum:"1"`
		FromYear *int    `json:"fromYear,omitempty" minimum:"2000" maximum:"2100"`
		Notes    *string `json:"notes,omitempty" maxLength:"2000"`
	}
}

type SetCurriculumContentsInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
	Body         struct {
		Version int                    `json:"version" minimum:"1"`
		Groups  []CurriculumGroup      `json:"groups" maxItems:"60"`
		Entries []CurriculumEntryInput `json:"entries" maxItems:"300"`
	}
}

type CurriculumVersionInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
	Body         struct {
		Version int `json:"version" minimum:"1"`
	}
}

type CurriculumDecisionInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
	Body         struct {
		Version   int    `json:"version" minimum:"1"`
		Comment   string `json:"comment,omitempty" maxLength:"2000" doc:"Required when returning"`
		Reference string `json:"reference,omitempty" maxLength:"200" doc:"Faculty board minute (Dean) or senate resolution (DVC teaching)"`
	}
}

type DeleteCurriculumInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
	Version      int    `query:"version" required:"true" minimum:"1" doc:"The version you last read"`
}

type CurriculumProblem struct {
	Code       string `json:"code" enum:"semester_empty,semester_below_min,semester_above_max,total_mismatch,course_not_active,group_empty,group_unsatisfiable"`
	Level      int    `json:"level,omitempty"`
	Semester   int    `json:"semester,omitempty"`
	Option     string `json:"option,omitempty"`
	Credits    int    `json:"credits,omitempty" doc:"Credits counted"`
	Limit      int    `json:"limit,omitempty" doc:"The minimum, maximum or total they were checked against"`
	CourseID   string `json:"courseId,omitempty" format:"uuid"`
	CourseCode string `json:"courseCode,omitempty"`
	Group      string `json:"group,omitempty"`
}

type CurriculumSemesterCredits struct {
	Level    int    `json:"level"`
	Semester int    `json:"semester"`
	Option   string `json:"option,omitempty" doc:"Empty before an option is chosen"`
	Credits  int    `json:"credits" doc:"Core courses plus each elective group's minimum"`
}

type CurriculumTotal struct {
	Option  string `json:"option,omitempty"`
	Credits int    `json:"credits" doc:"Across all levels; must equal the programme's total"`
}

type CurriculumChecks struct {
	OK        bool                        `json:"ok" doc:"Nothing stops submission (BR-FND-011)"`
	Problems  []CurriculumProblem         `json:"problems"`
	Semesters []CurriculumSemesterCredits `json:"semesters" doc:"The live credit counter, per level, semester and option"`
	Totals    []CurriculumTotal           `json:"totals"`
}

type CurriculumChecksOutput struct{ Body CurriculumChecks }

type CompareCurriculumInput struct {
	CurriculumID string `path:"curriculumId" format:"uuid"`
	Against      string `query:"against" format:"uuid" doc:"Another version of the same programme; default: the newest approved version for an earlier intake"`
}

type CurriculumEntryChange struct {
	Before CurriculumEntry `json:"before"`
	After  CurriculumEntry `json:"after"`
}

type CurriculumComparison struct {
	BaseID    string                  `json:"baseId,omitempty" format:"uuid" doc:"Absent: nothing to compare with, every course is added"`
	BaseLabel string                  `json:"baseLabel,omitempty" example:"v2 (2024)"`
	Added     []CurriculumEntry       `json:"added"`
	Removed   []CurriculumEntry       `json:"removed"`
	Changed   []CurriculumEntryChange `json:"changed" doc:"Same course and option, moved or with other credits, kind or group"`
}

type CurriculumComparisonOutput struct{ Body CurriculumComparison }

// ---------- operations ----------

var curriculumErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict,
	http.StatusUnprocessableEntity}

// RegisterCurricula adds the curriculum version operations (M02, Admin Flows A-07) to api.
func RegisterCurricula(api huma.API, svc *curriculum.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "createCurriculum", Method: http.MethodPost, Path: "/v1/curricula", Tags: []string{tagCurricula},
		Summary: "Start a curriculum version for an intake year, blank or copied (HOD, Vice-Dean programmes)",
		Description: "A draft. `curriculum.year_taken` (409): the programme already has a version for that intake. " +
			"`curriculum.programme_not_open` (409): the programme is closed or retired. A copy takes today's codes " +
			"and credits from the course bank and drops courses deleted since.",
		DefaultStatus: http.StatusCreated, Errors: curriculumErrors,
	}, func(ctx context.Context, in *CreateCurriculumInput) (*CreateCurriculumOutput, error) {
		var from *uuid.UUID
		if in.Body.CopyFrom != "" {
			id := uuid.MustParse(in.Body.CopyFrom)
			from = &id
		}
		v, err := svc.Create(ctx, uuid.MustParse(in.Body.ProgrammeID), in.Body.FromYear, in.Body.Notes, from)
		if err != nil {
			return nil, err
		}
		return &CreateCurriculumOutput{Location: "/v1/curricula/" + v.ID.String(), Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listCurricula", Method: http.MethodGet, Path: "/v1/curricula", Tags: []string{tagCurricula},
		Summary: "Browse curriculum versions, newest first (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListCurriculaInput) (*ListCurriculaOutput, error) {
		var f curriculum.Filter
		if in.ProgrammeID != "" {
			id := uuid.MustParse(in.ProgrammeID)
			f.ProgrammeID = &id
		}
		if in.DepartmentID != "" {
			id := uuid.MustParse(in.DepartmentID)
			f.DepartmentID = &id
		}
		if in.Status != "" {
			s := curriculum.Status(in.Status)
			f.Status = &s
		}
		if in.After != "" {
			id := uuid.MustParse(in.After)
			f.After = &id
		}
		p, err := svc.List(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := CurriculumPage{Items: make([]Curriculum, 0, len(p.Items))}
		for _, v := range p.Items {
			out.Items = append(out.Items, toCurriculum(v))
		}
		if p.NextAfter != nil {
			out.NextAfter = p.NextAfter.String()
		}
		return &ListCurriculaOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getCurriculum", Method: http.MethodGet, Path: "/v1/curricula/{curriculumId}", Tags: []string{tagCurricula},
		Summary: "Get one curriculum version with its groups, courses and approval history (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *CurriculumIDInput) (*CurriculumOutput, error) {
		v, err := svc.Get(ctx, uuid.MustParse(in.CurriculumID))
		if err != nil {
			return nil, err
		}
		return &CurriculumOutput{Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateCurriculum", Method: http.MethodPatch, Path: "/v1/curricula/{curriculumId}", Tags: []string{tagCurricula},
		Summary:     "Change the intake year or notes of a draft or returned version",
		Description: "`curriculum.locked` (409): it is in review or approved (BR-FND-008: a change means a new version).",
		Errors:      curriculumErrors,
	}, func(ctx context.Context, in *UpdateCurriculumInput) (*CurriculumOutput, error) {
		v, err := svc.Update(ctx, uuid.MustParse(in.CurriculumID), in.Body.Version, in.Body.FromYear, in.Body.Notes)
		if err != nil {
			return nil, err
		}
		return &CurriculumOutput{Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setCurriculumContents", Method: http.MethodPut, Path: "/v1/curricula/{curriculumId}/contents",
		Tags:    []string{tagCurricula},
		Summary: "Save the builder: replace every elective group and course of a draft or returned version",
		Description: "Levels and semesters must exist in the programme, options must be the programme's (from their " +
			"level on), elective courses need a group of the same level, semester and option, and each course appears " +
			"once per option. Course codes and credits are copied from the course bank. `curriculum.unknown_course` " +
			"(422): a course doesn't exist. Credit totals are not checked here; see `/checks`.",
		Errors: curriculumErrors,
	}, func(ctx context.Context, in *SetCurriculumContentsInput) (*CurriculumOutput, error) {
		groups := make([]curriculum.Group, 0, len(in.Body.Groups))
		for _, g := range in.Body.Groups {
			groups = append(groups, curriculum.Group{Code: g.Code, Level: g.Level, Semester: g.Semester, Option: g.Option,
				NameEN: g.NameEN, NameFR: g.NameFR, MinCredits: g.MinCredits})
		}
		entries := make([]curriculum.Entry, 0, len(in.Body.Entries))
		for _, e := range in.Body.Entries {
			entries = append(entries, curriculum.Entry{CourseID: uuid.MustParse(e.CourseID), Level: e.Level, Semester: e.Semester,
				Option: e.Option, Kind: curriculum.Kind(e.Kind), Group: e.Group})
		}
		v, err := svc.SetContents(ctx, uuid.MustParse(in.CurriculumID), in.Body.Version, groups, entries)
		if err != nil {
			return nil, err
		}
		return &CurriculumOutput{Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "checkCurriculum", Method: http.MethodGet, Path: "/v1/curricula/{curriculumId}/checks",
		Tags:    []string{tagCurricula},
		Summary: "Run the submission checks and the credit counter (anyone signed in); nothing is saved",
		Description: "BR-FND-011: every semester of every level has credits within the programme's limits, the total " +
			"across levels equals the programme's (per option), every course is active, and every elective group can " +
			"be satisfied. A semester counts its core courses plus each group's minimum.",
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *CurriculumIDInput) (*CurriculumChecksOutput, error) {
		r, err := svc.Check(ctx, uuid.MustParse(in.CurriculumID))
		if err != nil {
			return nil, err
		}
		return &CurriculumChecksOutput{Body: toChecks(r)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "compareCurriculum", Method: http.MethodGet, Path: "/v1/curricula/{curriculumId}/diff",
		Tags:    []string{tagCurricula},
		Summary: "What changed against another version: by default the one in force before it (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *CompareCurriculumInput) (*CurriculumComparisonOutput, error) {
		var against *uuid.UUID
		if in.Against != "" {
			id := uuid.MustParse(in.Against)
			against = &id
		}
		c, err := svc.Compare(ctx, uuid.MustParse(in.CurriculumID), against)
		if err != nil {
			return nil, err
		}
		out := CurriculumComparison{Added: toEntries(c.Diff.Added), Removed: toEntries(c.Diff.Removed),
			Changed: make([]CurriculumEntryChange, 0, len(c.Diff.Changed))}
		if c.Base != nil {
			out.BaseID, out.BaseLabel = c.Base.ID.String(), c.Base.Label()
		}
		for _, ch := range c.Diff.Changed {
			out.Changed = append(out.Changed, CurriculumEntryChange{Before: toEntry(ch.Before), After: toEntry(ch.After)})
		}
		return &CurriculumComparisonOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "submitCurriculum", Method: http.MethodPost, Path: "/v1/curricula/{curriculumId}/submit",
		Tags:    []string{tagCurricula},
		Summary: "Submit a draft or returned version to the Vice-Dean programmes (HOD, Vice-Dean programmes)",
		Description: "`curriculum.checks_failed` (422): `params.problems` lists what `/checks` reports. While the " +
			"institution is being set up, the version is recorded as approved at once (its curricula were approved " +
			"before the system existed).",
		Errors: curriculumErrors,
	}, func(ctx context.Context, in *CurriculumVersionInput) (*CurriculumOutput, error) {
		v, err := svc.Submit(ctx, uuid.MustParse(in.CurriculumID), in.Body.Version)
		if err != nil {
			return nil, err
		}
		return &CurriculumOutput{Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approveCurriculum", Method: http.MethodPost, Path: "/v1/curricula/{curriculumId}/approve",
		Tags:    []string{tagCurricula},
		Summary: "Approve the stage it waits on: Vice-Dean forwards, Dean approves at faculty board, DVC teaching approves for senate",
		Description: "Who may act depends on `waitingOn`: `vice_dean` needs the faculty's Vice-Dean programmes, `dean` the " +
			"faculty's Dean, `senate` the DVC teaching. The senate approval locks it (BR-FND-008). " +
			"`curriculum.own_submission` (403): you submitted it. `curriculum.already_decided` (403): you decided " +
			"another stage of this submission. `curriculum.wrong_status` (409): it isn't in review.",
		Errors: curriculumErrors,
	}, func(ctx context.Context, in *CurriculumDecisionInput) (*CurriculumOutput, error) {
		v, err := svc.Approve(ctx, uuid.MustParse(in.CurriculumID), in.Body.Version, in.Body.Comment, in.Body.Reference)
		if err != nil {
			return nil, err
		}
		return &CurriculumOutput{Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "returnCurriculum", Method: http.MethodPost, Path: "/v1/curricula/{curriculumId}/return",
		Tags:        []string{tagCurricula},
		Summary:     "Send a version in review back to the department with comments (whoever decides the current stage)",
		Description: "`comment` is required. The version becomes `returned`: editable again, then resubmitted.",
		Errors:      curriculumErrors,
	}, func(ctx context.Context, in *CurriculumDecisionInput) (*CurriculumOutput, error) {
		v, err := svc.Return(ctx, uuid.MustParse(in.CurriculumID), in.Body.Version, in.Body.Comment, in.Body.Reference)
		if err != nil {
			return nil, err
		}
		return &CurriculumOutput{Body: toCurriculum(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteCurriculum", Method: http.MethodDelete, Path: "/v1/curricula/{curriculumId}",
		Tags:    []string{tagCurricula},
		Summary: "Delete a draft or returned version (HOD, Vice-Dean programmes)", DefaultStatus: http.StatusNoContent,
		Description: "`curriculum.not_deletable` (409): it is in review or approved.",
		Errors:      curriculumErrors,
	}, func(ctx context.Context, in *DeleteCurriculumInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, uuid.MustParse(in.CurriculumID), in.Version)
	})
}

func toCurriculum(v curriculum.View) Curriculum {
	out := Curriculum{ID: v.ID.String(), ProgrammeID: v.ProgrammeID.String(), DepartmentID: v.DepartmentID.String(),
		Number: v.Number, FromYear: v.FromYear, Label: v.Label(), Notes: v.Notes, Status: string(v.Status),
		Phase: string(v.Phase), WaitingOn: string(curriculum.StageOf(v.Status)), SubmittedAt: utc(v.SubmittedAt),
		ApprovedAt: utc(v.ApprovedAt), Groups: make([]CurriculumGroup, 0, len(v.Groups)), Entries: toEntries(v.Entries),
		Decisions: make([]CurriculumDecision, 0, len(v.Decisions)), Version: v.Version.Version, CreatedAt: v.CreatedAt.UTC(),
		UpdatedAt: v.UpdatedAt.UTC()}
	if v.CopiedFrom != nil {
		out.CopiedFrom = v.CopiedFrom.String()
	}
	if v.SubmittedBy != nil {
		out.SubmittedBy = v.SubmittedBy.String()
	}
	for _, g := range v.Groups {
		out.Groups = append(out.Groups, CurriculumGroup{Code: g.Code, Level: g.Level, Semester: g.Semester, Option: g.Option,
			NameEN: g.NameEN, NameFR: g.NameFR, MinCredits: g.MinCredits})
	}
	for _, d := range v.Decisions {
		cd := CurriculumDecision{Stage: string(d.Stage), Outcome: string(d.Outcome), At: d.At.UTC(), Comment: d.Comment,
			Reference: d.Reference}
		if d.By != nil {
			cd.By = d.By.String()
		}
		out.Decisions = append(out.Decisions, cd)
	}
	return out
}

func toEntries(es []curriculum.Entry) []CurriculumEntry {
	out := make([]CurriculumEntry, 0, len(es))
	for _, e := range es {
		out = append(out, toEntry(e))
	}
	return out
}

func toEntry(e curriculum.Entry) CurriculumEntry {
	return CurriculumEntry{CourseID: e.CourseID.String(), CourseCode: e.CourseCode, Credits: e.Credits, Level: e.Level,
		Semester: e.Semester, Option: e.Option, Kind: string(e.Kind), Group: e.Group}
}

func toChecks(r curriculum.Report) CurriculumChecks {
	out := CurriculumChecks{OK: r.OK(), Problems: make([]CurriculumProblem, 0, len(r.Problems)),
		Semesters: make([]CurriculumSemesterCredits, 0, len(r.Semesters)), Totals: make([]CurriculumTotal, 0, len(r.Totals))}
	for _, p := range r.Problems {
		cp := CurriculumProblem{Code: p.Code, Level: p.Level, Semester: p.Semester, Option: p.Option, Credits: p.Credits,
			Limit: p.Limit, CourseCode: p.CourseCode, Group: p.Group}
		if p.CourseID != uuid.Nil {
			cp.CourseID = p.CourseID.String()
		}
		out.Problems = append(out.Problems, cp)
	}
	for _, s := range r.Semesters {
		out.Semesters = append(out.Semesters, CurriculumSemesterCredits{Level: s.Level, Semester: s.Semester, Option: s.Option,
			Credits: s.Credits})
	}
	for _, t := range r.Totals {
		out.Totals = append(out.Totals, CurriculumTotal{Option: t.Option, Credits: t.Credits})
	}
	return out
}
