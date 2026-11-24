package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/rules"
)

// ---------- wire types ----------

type RulesGrade struct {
	Letter   string  `json:"letter" minLength:"1" maxLength:"2" example:"B+" doc:"A capital letter, optionally followed by + or -"`
	Min      int     `json:"min" minimum:"0" maximum:"100" example:"70" doc:"Lowest whole mark of the grade"`
	Max      int     `json:"max" minimum:"0" maximum:"100" example:"79" doc:"Highest whole mark of the grade"`
	Point    float64 `json:"point" minimum:"0" maximum:"5" example:"3.5" doc:"Grade points"`
	RemarkEN string  `json:"remarkEn" maxLength:"60" example:"Very good"`
	RemarkFR string  `json:"remarkFr" maxLength:"60" example:"Très bien"`
}

type RulesScale struct {
	Grades   []RulesGrade `json:"grades" maxItems:"15" doc:"Must cover 0 to 100 with no gaps or overlaps before submission; returned highest first"`
	Rounding string       `json:"rounding" enum:"half_up,truncate" doc:"How a computed mark becomes the whole mark that is graded"`
}

type RulesWeights struct {
	CA   int `json:"ca" minimum:"0" maximum:"100" example:"30" doc:"Continuous assessment, % of the course mark"`
	Exam int `json:"exam" minimum:"0" maximum:"100" example:"70" doc:"Exam, % of the course mark; CA + exam = 100"`
}

type RulesPass struct {
	PassMark    int      `json:"passMark" minimum:"0" maximum:"100" example:"50" doc:"The lowest mark of a passing grade (BR-ASSESS-003)"`
	Compensable []string `json:"compensable" maxItems:"15" example:"[\"D+\",\"D\"]" doc:"Grades below the pass mark that can be compensated; empty: no compensation (BR-ASSESS-004)"`
	MinGPA      float64  `json:"minGpa" minimum:"0" maximum:"5" example:"2" doc:"Compensation needs a semester GPA of at least this"`
	MaxCourses  int      `json:"maxCourses" minimum:"0" maximum:"20" example:"2" doc:"Compensated courses per semester at most"`
}

type RulesStanding struct {
	Decimals       int     `json:"decimals" minimum:"0" maximum:"3" example:"2" doc:"GPAs are shown to this many decimals"`
	Rounding       string  `json:"rounding" enum:"half_up,truncate"`
	CGPA           string  `json:"cgpa" enum:"best_attempt,latest_attempt" doc:"Which attempt of a course counts in the cumulative GPA"`
	ProbationBelow float64 `json:"probationBelow" minimum:"0" maximum:"5" example:"2" doc:"A CGPA below this puts the student on probation (BR-ASSESS-006)"`
	WithdrawAfter  int     `json:"withdrawAfter" minimum:"0" maximum:"10" example:"2" doc:"Consecutive probations before withdrawal; 0: never"`
}

type RulesResits struct {
	Grades    []string `json:"grades" maxItems:"15" example:"[\"D+\",\"D\",\"F\"]" doc:"Grades that may resit (BR-ASSESS-005)"`
	RequireCA bool     `json:"requireCa" doc:"Only with the CA submitted"`
	Cap       string   `json:"cap,omitempty" maxLength:"2" example:"C" doc:"The highest grade a resit can give; empty: no cap"`
	Fee       int64    `json:"fee" minimum:"0" example:"10000" doc:"Per course, in the school's currency; 0: free"`
	Mark      string   `json:"mark" enum:"replace_exam,replace_mark" doc:"replace_exam: CA is carried over and the resit takes the exam's place"`
}

// RulesSections is what a version sets. Absent sections aren't set: a university version sets
// all five before it is submitted; a faculty override sets only weights, pass and resits.
type RulesSections struct {
	Scale    *RulesScale    `json:"scale,omitempty" doc:"University-wide only"`
	Weights  *RulesWeights  `json:"weights,omitempty"`
	Pass     *RulesPass     `json:"pass,omitempty"`
	Standing *RulesStanding `json:"standing,omitempty" doc:"University-wide only"`
	Resits   *RulesResits   `json:"resits,omitempty"`
}

type AcademicRules struct {
	ID         string        `json:"id" format:"uuid"`
	FacultyID  string        `json:"facultyId,omitempty" format:"uuid" doc:"Set: this faculty's override; absent: university-wide"`
	Label      string        `json:"label,omitempty" example:"v4.1" doc:"Approved versions only: v4, or v4.1 for an override on v4"`
	FromYear   int           `json:"fromYear" example:"2027" doc:"Academic year it applies from: 2027 = 2027/28"`
	Status     string        `json:"status" enum:"draft,pending,approved,rejected" doc:"pending: waiting for the Vice-Chancellor"`
	Phase      string        `json:"phase,omitempty" enum:"scheduled,in_force,superseded" doc:"Approved versions only"`
	Changes    []string      `json:"changes" doc:"Sections it changes against the approved version of its scope it replaces"`
	Rules      RulesSections `json:"rules"`
	Origin     string        `json:"origin" enum:"blank,defaults,copy"`
	CopiedFrom string        `json:"copiedFrom,omitempty" format:"uuid"`
	Reason     string        `json:"reason,omitempty" doc:"Why, given on submit; shown to the Vice-Chancellor"`
	ProposedBy string        `json:"proposedBy,omitempty" format:"uuid" doc:"Can't approve or reject it (BR-ACCESS-019)"`
	ProposedAt *time.Time    `json:"proposedAt,omitempty"`
	DecidedBy  string        `json:"decidedBy,omitempty" format:"uuid" doc:"Absent on an approved version: approved at once while the school was onboarding"`
	DecidedAt  *time.Time    `json:"decidedAt,omitempty"`
	Comment    string        `json:"comment,omitempty" doc:"The Vice-Chancellor's"`
	Version    int           `json:"version" doc:"Send this back with every change"`
	CreatedAt  time.Time     `json:"createdAt"`
	UpdatedAt  time.Time     `json:"updatedAt"`
}

type AcademicRulesOutput struct{ Body AcademicRules }

type AcademicRulesIDInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
}

type CreateAcademicRulesInput struct {
	Body struct {
		FacultyID string `json:"facultyId,omitempty" format:"uuid" doc:"An active faculty or school, for its override; absent: university-wide"`
		FromYear  int    `json:"fromYear" minimum:"2000" maximum:"2100" example:"2027" doc:"Academic year it would apply from; can change until submitted"`
		Start     string `json:"start" enum:"defaults,copy,blank" doc:"defaults: the LMD defaults (university only); copy: copyFrom's sections"`
		CopyFrom  string `json:"copyFrom,omitempty" format:"uuid" doc:"With start=copy: a version of the same scope"`
	}
}

type CreateAcademicRulesOutput struct {
	Location string `header:"Location"`
	Body     AcademicRules
}

type ListAcademicRulesInput struct {
	Scope     string `query:"scope" enum:"university,faculty" doc:"university: the university's own versions; faculty: overrides"`
	FacultyID string `query:"facultyId" format:"uuid" doc:"One faculty's overrides"`
	Status    string `query:"status" enum:"draft,pending,approved,rejected" doc:"e.g. pending: what waits on the Vice-Chancellor"`
	Limit     int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After     string `query:"after" format:"uuid" doc:"nextAfter from the previous page"`
}

type AcademicRulesPage struct {
	Items     []AcademicRules `json:"items" doc:"Newest first"`
	NextAfter string          `json:"nextAfter,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListAcademicRulesOutput struct{ Body AcademicRulesPage }

type UpdateAcademicRulesInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
	Body    struct {
		Version  int `json:"version" minimum:"1"`
		FromYear int `json:"fromYear" minimum:"2000" maximum:"2100"`
	}
}

type SetAcademicRulesInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
	Body    struct {
		Version int           `json:"version" minimum:"1"`
		Rules   RulesSections `json:"rules"`
	}
}

type SubmitAcademicRulesInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
	Body    struct {
		Version  int    `json:"version" minimum:"1"`
		Reason   string `json:"reason,omitempty" maxLength:"2000" example:"Senate resolution 2026/14" doc:"Why; required once the school is live"`
		FromYear *int   `json:"fromYear,omitempty" minimum:"2000" maximum:"2100" doc:"Change the year on the way"`
	}
}

type AcademicRulesVersionInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
	Body    struct {
		Version int `json:"version" minimum:"1"`
	}
}

type DecideAcademicRulesInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
	Body    struct {
		Version int    `json:"version" minimum:"1"`
		Comment string `json:"comment,omitempty" maxLength:"2000" doc:"Required when rejecting"`
	}
}

type DeleteAcademicRulesInput struct {
	RulesID string `path:"rulesId" format:"uuid"`
	Version int    `query:"version" required:"true" minimum:"1" doc:"The version you last read"`
}

type RulesProblem struct {
	Section string         `json:"section,omitempty" enum:"grade_scale,weights,pass,standing,resits"`
	Code    string         `json:"code" enum:"section.missing,override.empty,override.no_university_rules,scale.too_few,scale.duplicate_letter,scale.gap,scale.overlap,scale.points_order,weights.sum,pass.not_boundary,pass.unknown_grade,pass.compensable_passes,pass.no_courses,resits.unknown_grade,resits.passing_grade,resits.cap_fails,standing.probation_above_scale"`
	Params  map[string]any `json:"params,omitempty" doc:"e.g. scale.gap: from, to; scale.overlap: from, to, grades"`
}

type AcademicRulesChecks struct {
	OK       bool           `json:"ok" doc:"Nothing stops submission"`
	Problems []RulesProblem `json:"problems"`
	Earliest int            `json:"earliestYear" example:"2027" doc:"The first academic year this change may apply from: next year once rules of its scope are in force"`
}

type AcademicRulesChecksOutput struct{ Body AcademicRulesChecks }

type TryAcademicRulesInput struct {
	RulesID string  `path:"rulesId" format:"uuid"`
	Mark    float64 `query:"mark" required:"true" minimum:"0" maximum:"100" example:"54.5" doc:"A course mark out of 100"`
}

type GradedMark struct {
	Mark     float64 `json:"mark" example:"54.5"`
	Rounded  int     `json:"rounded" example:"55" doc:"The whole mark that is graded"`
	Letter   string  `json:"letter,omitempty" example:"C+" doc:"Absent: no grade holds the mark (a gap in the scale)"`
	Point    float64 `json:"point" example:"2.5"`
	RemarkEN string  `json:"remarkEn,omitempty"`
	RemarkFR string  `json:"remarkFr,omitempty"`
	Outcome  string  `json:"outcome,omitempty" enum:"passed,compensable,failed" doc:"Absent without a pass section"`
	Resit    bool    `json:"resit" doc:"The grade may resit"`
}

type GradedMarkOutput struct{ Body GradedMark }

type EffectiveRulesInput struct {
	FacultyID string `query:"facultyId" format:"uuid" doc:"What applies in this faculty, overrides included; absent: university-wide"`
	Year      int    `query:"year" minimum:"0" maximum:"2100" doc:"Academic year; absent: this year"`
}

type RulesSource struct {
	RulesID   string `json:"rulesId" format:"uuid"`
	Label     string `json:"label" example:"v4"`
	FacultyID string `json:"facultyId,omitempty" format:"uuid" doc:"Set: the faculty's override sets this section"`
	Since     int    `json:"since" example:"2025" doc:"First academic year it has applied unchanged"`
}

type EffectiveRules struct {
	Year      int                    `json:"year" example:"2026"`
	FacultyID string                 `json:"facultyId,omitempty" format:"uuid"`
	Rules     RulesSections          `json:"rules" doc:"Empty when no rules are approved for that year yet"`
	Sources   map[string]RulesSource `json:"sources" doc:"Per section: the version that sets it"`
}

type EffectiveRulesOutput struct{ Body EffectiveRules }

// ---------- operations ----------

var rulesErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict,
	http.StatusUnprocessableEntity}

// RegisterAcademicRules adds the academic rules operations (A-08) to api.
func RegisterAcademicRules(api huma.API, svc *rules.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "getEffectiveAcademicRules", Method: http.MethodGet, Path: "/v1/academic-rules/effective", Tags: []string{tagRules},
		Summary: "The rules in force in an academic year, university-wide or in a faculty (anyone signed in)",
		Description: "Each section names the version that sets it and the first year it has applied unchanged. " +
			"A faculty's override replaces the university's weights, pass and compensation, or resits.",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *EffectiveRulesInput) (*EffectiveRulesOutput, error) {
		var year *int
		if in.Year != 0 {
			year = &in.Year
		}
		e, err := svc.Effective(ctx, optUUID(in.FacultyID), year)
		if err != nil {
			return nil, err
		}
		out := EffectiveRules{Year: e.Year, FacultyID: uuidStr(e.FacultyID), Rules: toRulesSections(e.Rules),
			Sources: make(map[string]RulesSource, len(e.Sources))}
		for s, src := range e.Sources {
			out.Sources[string(s)] = RulesSource{RulesID: src.VersionID.String(), Label: src.Label, FacultyID: uuidStr(src.FacultyID), Since: src.Since}
		}
		return &EffectiveRulesOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createAcademicRules", Method: http.MethodPost, Path: "/v1/academic-rules", Tags: []string{tagRules},
		Summary: "Start a change to the academic rules: from the LMD defaults, a copy, or blank (registrar)",
		Description: "A draft, for the university or one faculty. `rules.open_change` (409): that scope already has a " +
			"draft or a pending change. `rules.copy_scope` (422): copyFrom belongs to another scope.",
		DefaultStatus: http.StatusCreated, Errors: rulesErrors,
	}, func(ctx context.Context, in *CreateAcademicRulesInput) (*CreateAcademicRulesOutput, error) {
		v, err := svc.Create(ctx, optUUID(in.Body.FacultyID), in.Body.FromYear, rules.Origin(in.Body.Start), optUUID(in.Body.CopyFrom))
		if err != nil {
			return nil, err
		}
		return &CreateAcademicRulesOutput{Location: "/v1/academic-rules/" + v.ID.String(), Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listAcademicRules", Method: http.MethodGet, Path: "/v1/academic-rules", Tags: []string{tagRules},
		Summary: "The rules history, newest first",
		Description: "Anyone signed in sees approved versions; the registrar and the Vice-Chancellor also see drafts, " +
			"pending and rejected changes.",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListAcademicRulesInput) (*ListAcademicRulesOutput, error) {
		f := rules.Filter{Scope: rules.Scope(in.Scope), FacultyID: optUUID(in.FacultyID), After: optUUID(in.After)}
		if in.Status != "" {
			s := rules.Status(in.Status)
			f.Status = &s
		}
		p, err := svc.List(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := AcademicRulesPage{Items: make([]AcademicRules, 0, len(p.Items))}
		for _, v := range p.Items {
			out.Items = append(out.Items, toAcademicRules(v))
		}
		if p.NextAfter != nil {
			out.NextAfter = p.NextAfter.String()
		}
		return &ListAcademicRulesOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getAcademicRules", Method: http.MethodGet, Path: "/v1/academic-rules/{rulesId}", Tags: []string{tagRules},
		Summary: "One version of the academic rules",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *AcademicRulesIDInput) (*AcademicRulesOutput, error) {
		v, err := svc.Get(ctx, uuid.MustParse(in.RulesID))
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateAcademicRules", Method: http.MethodPatch, Path: "/v1/academic-rules/{rulesId}", Tags: []string{tagRules},
		Summary:     "Change the academic year a draft applies from (registrar)",
		Description: "`rules.locked` (409): it was submitted.",
		Errors:      rulesErrors,
	}, func(ctx context.Context, in *UpdateAcademicRulesInput) (*AcademicRulesOutput, error) {
		v, err := svc.Update(ctx, uuid.MustParse(in.RulesID), in.Body.Version, in.Body.FromYear)
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setAcademicRules", Method: http.MethodPut, Path: "/v1/academic-rules/{rulesId}/rules", Tags: []string{tagRules},
		Summary: "Save a draft's sections (registrar)",
		Description: "Replaces every section. Impossible values are refused (422); gaps, overlaps and unknown grades " +
			"are not: a draft may be half done, and `/checks` lists what still stops submission. An override may " +
			"set only weights, pass and resits.",
		Errors: rulesErrors,
	}, func(ctx context.Context, in *SetAcademicRulesInput) (*AcademicRulesOutput, error) {
		v, err := svc.SetRules(ctx, uuid.MustParse(in.RulesID), in.Body.Version, fromRulesSections(in.Body.Rules))
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "checkAcademicRules", Method: http.MethodGet, Path: "/v1/academic-rules/{rulesId}/checks", Tags: []string{tagRules},
		Summary: "What stops a version being submitted, and the earliest year it may apply from; nothing is saved",
		Description: "The scale covers 0 to 100 with no gaps or overlaps, each letter once, higher grades never earn " +
			"fewer points; CA + exam = 100; the pass mark starts a grade; compensable and resit grades exist and fail; " +
			"the resit cap passes. An override is checked against the university rules for its year.",
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *AcademicRulesIDInput) (*AcademicRulesChecksOutput, error) {
		r, err := svc.Check(ctx, uuid.MustParse(in.RulesID))
		if err != nil {
			return nil, err
		}
		out := AcademicRulesChecks{OK: len(r.Problems) == 0, Problems: make([]RulesProblem, 0, len(r.Problems)), Earliest: r.Earliest}
		for _, p := range r.Problems {
			out.Problems = append(out.Problems, RulesProblem{Section: string(p.Section), Code: p.Code, Params: p.Params})
		}
		return &AcademicRulesChecksOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "tryAcademicRules", Method: http.MethodGet, Path: "/v1/academic-rules/{rulesId}/grade", Tags: []string{tagRules},
		Summary: "Grade a course mark under a version: the live preview (\"try a course mark\"); nothing is saved",
		Description: "An override is tried on top of the university rules for its year. " +
			"`rules.no_university_rules` (409): there are none yet.",
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *TryAcademicRulesInput) (*GradedMarkOutput, error) {
		res, err := svc.Try(ctx, uuid.MustParse(in.RulesID), in.Mark)
		if err != nil {
			return nil, err
		}
		out := GradedMark{Mark: res.Mark, Rounded: res.Rounded, Outcome: string(res.Outcome), Resit: res.Resit}
		if g := res.Grade; g != nil {
			out.Letter, out.Point, out.RemarkEN, out.RemarkFR = g.Letter, g.Point, g.RemarkEN, g.RemarkFR
		}
		return &GradedMarkOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "submitAcademicRules", Method: http.MethodPost, Path: "/v1/academic-rules/{rulesId}/submit", Tags: []string{tagRules},
		Summary: "Send a draft to the Vice-Chancellor, with the reason (registrar)",
		Description: "`rules.checks_failed` (409): problems remain (params.problems, as `/checks`). `rules.year_started` " +
			"(409): once rules of its scope are in force, a change applies from next year at the earliest " +
			"(params.earliest). `rules.year_taken` (409): an approved version of its scope starts that year. While " +
			"the school is onboarding it is approved at once.",
		Errors: rulesErrors,
	}, func(ctx context.Context, in *SubmitAcademicRulesInput) (*AcademicRulesOutput, error) {
		v, err := svc.Submit(ctx, uuid.MustParse(in.RulesID), in.Body.Version, in.Body.Reason, in.Body.FromYear)
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "withdrawAcademicRules", Method: http.MethodPost, Path: "/v1/academic-rules/{rulesId}/withdraw", Tags: []string{tagRules},
		Summary: "Take a pending change back to a draft, before the Vice-Chancellor decides (registrar)",
		Errors:  rulesErrors,
	}, func(ctx context.Context, in *AcademicRulesVersionInput) (*AcademicRulesOutput, error) {
		v, err := svc.Withdraw(ctx, uuid.MustParse(in.RulesID), in.Body.Version)
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approveAcademicRules", Method: http.MethodPost, Path: "/v1/academic-rules/{rulesId}/approve", Tags: []string{tagRules},
		Summary: "Approve a pending change (Vice-Chancellor)",
		Description: "It applies from its year and gets its label (v5, or v4.1 for an override on v4). " +
			"`rules.own_proposal` (403): you submitted it (BR-ACCESS-019). `rules.year_started` (409): its year began " +
			"while it waited; the registrar withdraws it and picks a later year.",
		Errors: rulesErrors,
	}, func(ctx context.Context, in *DecideAcademicRulesInput) (*AcademicRulesOutput, error) {
		v, err := svc.Approve(ctx, uuid.MustParse(in.RulesID), in.Body.Version, in.Body.Comment)
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "rejectAcademicRules", Method: http.MethodPost, Path: "/v1/academic-rules/{rulesId}/reject", Tags: []string{tagRules},
		Summary:     "Reject a pending change, saying why (Vice-Chancellor)",
		Description: "It stays in the history. `rules.own_proposal` (403): you submitted it.",
		Errors:      rulesErrors,
	}, func(ctx context.Context, in *DecideAcademicRulesInput) (*AcademicRulesOutput, error) {
		v, err := svc.Reject(ctx, uuid.MustParse(in.RulesID), in.Body.Version, in.Body.Comment)
		if err != nil {
			return nil, err
		}
		return &AcademicRulesOutput{Body: toAcademicRules(v)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteAcademicRules", Method: http.MethodDelete, Path: "/v1/academic-rules/{rulesId}", Tags: []string{tagRules},
		Summary: "Discard a draft (registrar)", DefaultStatus: http.StatusNoContent,
		Description: "`rules.wrong_status` (409): it was submitted; anything submitted stays in the history.",
		Errors:      rulesErrors,
	}, func(ctx context.Context, in *DeleteAcademicRulesInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, uuid.MustParse(in.RulesID), in.Version)
	})
}

func optUUID(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id := uuid.MustParse(s)
	return &id
}

func uuidStr(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func toAcademicRules(v rules.View) AcademicRules {
	out := AcademicRules{ID: v.ID.String(), FacultyID: uuidStr(v.FacultyID), Label: v.Label(), FromYear: v.FromYear,
		Status: string(v.Status), Phase: string(v.Phase), Changes: make([]string, 0, len(v.Changes)), Rules: toRulesSections(v.Rules),
		Origin: string(v.Origin), CopiedFrom: uuidStr(v.CopiedFrom), Reason: v.Reason, ProposedBy: uuidStr(v.ProposedBy),
		ProposedAt: v.ProposedAt, DecidedBy: uuidStr(v.DecidedBy), DecidedAt: v.DecidedAt, Comment: v.Comment, Version: v.Version.Version,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	for _, s := range v.Changes {
		out.Changes = append(out.Changes, string(s))
	}
	return out
}

func toRulesSections(r rules.Rules) RulesSections {
	var out RulesSections
	if s := r.Scale; s != nil {
		x := RulesScale{Rounding: string(s.Rounding), Grades: make([]RulesGrade, 0, len(s.Grades))}
		for _, g := range s.Grades {
			x.Grades = append(x.Grades, RulesGrade{Letter: g.Letter, Min: g.Min, Max: g.Max, Point: g.Point, RemarkEN: g.RemarkEN, RemarkFR: g.RemarkFR})
		}
		out.Scale = &x
	}
	if w := r.Weights; w != nil {
		out.Weights = &RulesWeights{CA: w.CA, Exam: w.Exam}
	}
	if p := r.Pass; p != nil {
		out.Pass = &RulesPass{PassMark: p.PassMark, Compensable: nonNil(p.Compensable), MinGPA: p.MinGPA, MaxCourses: p.MaxCourses}
	}
	if s := r.Standing; s != nil {
		out.Standing = &RulesStanding{Decimals: s.Decimals, Rounding: string(s.Rounding), CGPA: string(s.CGPA),
			ProbationBelow: s.ProbationBelow, WithdrawAfter: s.WithdrawAfter}
	}
	if x := r.Resits; x != nil {
		out.Resits = &RulesResits{Grades: nonNil(x.Grades), RequireCA: x.RequireCA, Cap: x.Cap, Fee: x.Fee, Mark: string(x.Mark)}
	}
	return out
}

func fromRulesSections(in RulesSections) rules.Rules {
	var out rules.Rules
	if s := in.Scale; s != nil {
		x := rules.Scale{Rounding: rules.Rounding(s.Rounding), Grades: make([]rules.Grade, 0, len(s.Grades))}
		for _, g := range s.Grades {
			x.Grades = append(x.Grades, rules.Grade{Letter: g.Letter, Min: g.Min, Max: g.Max, Point: g.Point, RemarkEN: g.RemarkEN, RemarkFR: g.RemarkFR})
		}
		out.Scale = &x
	}
	if w := in.Weights; w != nil {
		out.Weights = &rules.Weights{CA: w.CA, Exam: w.Exam}
	}
	if p := in.Pass; p != nil {
		out.Pass = &rules.Pass{PassMark: p.PassMark, Compensable: p.Compensable, MinGPA: p.MinGPA, MaxCourses: p.MaxCourses}
	}
	if s := in.Standing; s != nil {
		out.Standing = &rules.Standing{Decimals: s.Decimals, Rounding: rules.Rounding(s.Rounding), CGPA: rules.CGPAPolicy(s.CGPA),
			ProbationBelow: s.ProbationBelow, WithdrawAfter: s.WithdrawAfter}
	}
	if x := in.Resits; x != nil {
		out.Resits = &rules.Resits{Grades: x.Grades, RequireCA: x.RequireCA, Cap: x.Cap, Fee: x.Fee, Mark: rules.ResitMark(x.Mark)}
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
