// Package assessmenthttp is the API of the assessment modules: marks (M13, A-19) and
// deliberations (M15, A-20).
package assessmenthttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/platform/i18n"
)

const tagMarks = "Marks sheets"

// Tags lists this module's resources, in the order the docs show them.
func Tags() []*huma.Tag {
	return []*huma.Tag{
		{Name: tagMarks, Description: "One marks sheet per offering: CA items, marks entry by its lecturers, submission, and the HOD and Dean's review (M13, A-19)."},
		{Name: tagTranscripts, Description: "Transcripts and attestations: requests, issuing once no hold blocks the student, verification codes and reissues; the resit list (M16, A-21)."},
		{Name: tagResults, Description: "A cohort's jury: convened once every sheet is approved, outcomes set apart from the rules' proposal with a reason, minutes signed by the president, results published by the Registrar (M15, A-20)."},
		{Name: tagAppeals, Description: "Grade appeals: recorded by the Registry within the window after publication, decided by the Dean, with a blind second marking by someone who didn't mark the course; changed and upheld grades are logged for good (M15, A-21)."},
		{Name: tagResitSheets, Description: "Resit marks: one sheet per course on the resit list, entered by its lecturers, approved by the HOD (never who entered them); approval records each mark, capped at the rules' cap grade, in the student's published results (M15, A-21)."},
	}
}

// ---------- wire types ----------

type MarksItem struct {
	Code string `json:"code" minLength:"1" maxLength:"8" example:"TP" doc:"A capital letter, then up to 7 capitals or digits"`
	Name string `json:"name" minLength:"1" maxLength:"60" example:"Practical work"`
	Max  string `json:"max" example:"10" doc:"The item's maximum, one decimal at most; the maxima add up to the CA weight before submission"`
}

type MarksCell struct {
	Item  string `json:"item" doc:"A CA item's code; empty: the exam"`
	Score string `json:"score,omitempty" example:"7.5"`
	Flag  string `json:"flag,omitempty" enum:"ABS,EXC" doc:"ABS counts 0; EXC leaves no total (sits it later)"`
}

type MarksRow struct {
	StudentID string      `json:"studentId" format:"uuid"`
	Matricule string      `json:"matricule"`
	Name      string      `json:"name"`
	Cells     []MarksCell `json:"cells" doc:"The cells entered; a missing item is blank"`
	CA        string      `json:"ca,omitempty" doc:"CA items added up, once every CA cell is filled"`
	Total     string      `json:"total,omitempty" doc:"CA + exam out of 100: computed, never typed (BR-ASSESS-008)"`
	Grade     string      `json:"grade,omitempty" example:"B+" doc:"Under the academic rules of the semester's year (A-08)"`
	Outcome   string      `json:"outcome,omitempty" enum:"passed,compensable,failed"`
	Missing   int         `json:"missing" doc:"Blank cells"`
	Excused   bool        `json:"excused"`
}

type MarksProblem struct {
	Code   string         `json:"code" enum:"ca_items_total,no_students,missing_marks"`
	Params map[string]any `json:"params,omitempty"`
}

type MarksDecision struct {
	Stage   string    `json:"stage" enum:"lecturer,hod,dean"`
	Outcome string    `json:"outcome" enum:"submitted,routed,approved,returned"`
	By      string    `json:"by,omitempty" format:"uuid" doc:"Absent when routed by the system"`
	At      time.Time `json:"at"`
	Comment string    `json:"comment,omitempty"`
}

type MarksSummary struct {
	Students int            `json:"students"`
	Complete int            `json:"complete"`
	Excused  int            `json:"excused"`
	Missing  int            `json:"missing" doc:"Students with a blank cell"`
	Mean     *float64       `json:"mean,omitempty" doc:"Of the totals known, out of 100"`
	Passed   int            `json:"passed"`
	ByGrade  map[string]int `json:"byGrade"`
}

type MarksRights struct {
	Enter   bool   `json:"enter" doc:"Enter marks and set CA items (the offering's lecturers, while a draft)"`
	Submit  bool   `json:"submit"`
	Approve bool   `json:"approve"`
	Return  bool   `json:"return"`
	Why     string `json:"why,omitempty" enum:"own_marks" doc:"Why you can't decide a sheet you otherwise would: you entered marks on it (BR-ACCESS-001)"`
}

type MarksSheet struct {
	ID            string          `json:"id" format:"uuid"`
	OfferingID    string          `json:"offeringId" format:"uuid"`
	SemesterID    string          `json:"semesterId" format:"uuid"`
	DepartmentID  string          `json:"departmentId" format:"uuid"`
	CourseCode    string          `json:"courseCode" example:"CSC301"`
	Group         string          `json:"group" example:"G2"`
	Title         string          `json:"title" example:"Data Structures & Algorithms"`
	CAWeight      int             `json:"caWeight" example:"30" doc:"CA is out of this; copied from the course when the sheet was opened (BR-FND-013)"`
	ExamWeight    int             `json:"examWeight" example:"70" doc:"The exam is out of this"`
	Status        string          `json:"status" enum:"draft,at_hod,at_dean,approved"`
	ReturnComment string          `json:"returnComment,omitempty" doc:"What the reviewer asked to fix"`
	SubmittedAt   *time.Time      `json:"submittedAt,omitempty"`
	ApprovedAt    *time.Time      `json:"approvedAt,omitempty"`
	Items         []MarksItem     `json:"items"`
	Rows          []MarksRow      `json:"rows" doc:"One per student registered on the offering, by matricule"`
	Problems      []MarksProblem  `json:"problems" doc:"What stops submission"`
	Summary       MarksSummary    `json:"summary"`
	Graded        bool            `json:"graded" doc:"Academic rules are in force for the semester's year, so totals have grades"`
	Decisions     []MarksDecision `json:"decisions" doc:"Oldest first"`
	Rights        MarksRights     `json:"rights"`
	Version       int             `json:"version" doc:"Send it back with items, submit and decisions"`
}

type MarksSheetOutput struct{ Body MarksSheet }

type OfferingMarksInput struct {
	OfferingID string `path:"offeringId" format:"uuid"`
}

type SheetIDInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
}

type SetItemsInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Version int         `json:"version" minimum:"1"`
		Items   []MarksItem `json:"items" maxItems:"10"`
	}
}

type MarksEntry struct {
	StudentID string `json:"studentId" format:"uuid"`
	Item      string `json:"item" maxLength:"8" doc:"A CA item's code; empty: the exam"`
	Score     string `json:"score,omitempty" example:"7.5" doc:"One decimal at most"`
	Flag      string `json:"flag,omitempty" enum:"ABS,EXC"`
}

type EnterInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Entries []MarksEntry `json:"entries" minItems:"1" maxItems:"2000" doc:"Neither score nor flag clears the cell"`
	}
}

type SheetVersionInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Version int `json:"version" minimum:"1"`
	}
}

type DecideSheetInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Version int    `json:"version" minimum:"1"`
		Comment string `json:"comment,omitempty" maxLength:"2000" doc:"Required when returning: what to fix"`
	}
}

type ProgressInput struct {
	SemesterID   string `query:"semesterId" required:"true" format:"uuid"`
	Mine         bool   `query:"mine" doc:"The offerings I teach"`
	DepartmentID string `query:"departmentId" format:"uuid"`
	Status       string `query:"status" enum:"not_started,draft,at_hod,at_dean,approved"`
}

type ProgressRow struct {
	OfferingID   string `json:"offeringId" format:"uuid"`
	DepartmentID string `json:"departmentId" format:"uuid"`
	CourseCode   string `json:"courseCode"`
	Group        string `json:"group"`
	Title        string `json:"title"`
	SheetID      string `json:"sheetId,omitempty" format:"uuid"`
	Status       string `json:"status" enum:"not_started,draft,at_hod,at_dean,approved"`
	Returned     bool   `json:"returned" doc:"A draft sent back by a reviewer"`
}

type ProgressOutput struct {
	Body struct {
		Items  []ProgressRow  `json:"items"`
		Counts map[string]int `json:"counts" doc:"By status"`
	}
}

// ---------- operations ----------

func op(o huma.Operation) huma.Operation {
	o.Metadata = map[string]any{"module": "M13"}
	o.Tags = []string{tagMarks}
	o.Errors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	if o.Method == http.MethodPost && o.DefaultStatus == 0 {
		o.DefaultStatus = http.StatusOK
	}
	return o
}

// RegisterMarks adds the marks sheet operations (M13, A-19) to api.
func RegisterMarks(api huma.API, svc *marks.Service) {
	huma.Register(api, op(huma.Operation{OperationID: "openMarksSheet", Method: http.MethodGet, Path: "/v1/offerings/{offeringId}/marks",
		Summary: "An offering's marks sheet; its lecturers open it the first time (L-13)",
		Description: "The course's CA / exam weighting is copied in when a lecturer first opens it. Others who read the unit's " +
			"marks get `marks.not_found` until then. `marks.offering_not_approved` (409): only an approved offering has marks."}),
		func(ctx context.Context, in *OfferingMarksInput) (*MarksSheetOutput, error) {
			v, err := svc.Open(ctx, uuid.MustParse(in.OfferingID))
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "getMarksSheet", Method: http.MethodGet, Path: "/v1/marks-sheets/{sheetId}",
		Summary: "One marks sheet, with each student's line, the checks, a summary and what you may do"}),
		func(ctx context.Context, in *SheetIDInput) (*MarksSheetOutput, error) {
			v, err := svc.Get(ctx, uuid.MustParse(in.SheetID))
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "setMarksItems", Method: http.MethodPut, Path: "/v1/marks-sheets/{sheetId}/items",
		Summary: "Replace a draft's CA items (its lecturers)",
		Description: "A removed item takes its marks with it. Each maximum is at most the CA weight; that they add up to it " +
			"is a check at submission (BR-ASSESS-007). `marks.locked` (409): submitted."}),
		func(ctx context.Context, in *SetItemsInput) (*MarksSheetOutput, error) {
			items := make([]marks.Item, 0, len(in.Body.Items))
			for _, it := range in.Body.Items {
				max, ok := marks.ParseTenths(it.Max)
				if !ok {
					return nil, huma.Error422UnprocessableEntity("max: a mark with one decimal at most")
				}
				items = append(items, marks.Item{Code: it.Code, Name: it.Name, Max: max})
			}
			v, err := svc.SetItems(ctx, uuid.MustParse(in.SheetID), in.Body.Version, items)
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "enterMarks", Method: http.MethodPost, Path: "/v1/marks-sheets/{sheetId}/marks",
		Summary: "Enter marks: the grid's autosave (its lecturers, while a draft)",
		Description: "All or nothing: `marks.out_of_range`, `marks.not_registered`, `marks.unknown_item` (422) name the cell. " +
			"The last write wins per cell, so no version is sent. Everyone who enters a mark can never approve the sheet."}),
		func(ctx context.Context, in *EnterInput) (*MarksSheetOutput, error) {
			entries := make([]marks.Entry, 0, len(in.Body.Entries))
			for _, e := range in.Body.Entries {
				x := marks.Entry{StudentID: uuid.MustParse(e.StudentID), Item: e.Item, Flag: marks.Flag(e.Flag)}
				if e.Score != "" {
					t, ok := marks.ParseTenths(e.Score)
					if !ok {
						return nil, huma.Error422UnprocessableEntity("score: a mark with one decimal at most")
					}
					x.Score = &t
				}
				entries = append(entries, x)
			}
			v, err := svc.Enter(ctx, uuid.MustParse(in.SheetID), entries)
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "submitMarksSheet", Method: http.MethodPost, Path: "/v1/marks-sheets/{sheetId}/submit",
		Summary: "Submit a complete draft for review (its lecturers, L-15)",
		Description: "`marks.checks_failed` (409, params.problems): CA items don't add up to the CA weight, or cells are blank. " +
			"It goes to the HOD, or straight to the Dean when the HOD entered marks on it or there is none (BR-ASSESS-010)."}),
		func(ctx context.Context, in *SheetVersionInput) (*MarksSheetOutput, error) {
			v, err := svc.Submit(ctx, uuid.MustParse(in.SheetID), in.Body.Version)
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "approveMarksSheet", Method: http.MethodPost, Path: "/v1/marks-sheets/{sheetId}/approve",
		Summary:     "Approve a sheet at your step: the HOD passes it to the Dean; the Dean's approval is final (A-19)",
		Description: "`marks.own_marks` (403): you entered marks on it (BR-ACCESS-001)."}),
		func(ctx context.Context, in *DecideSheetInput) (*MarksSheetOutput, error) {
			v, err := svc.Approve(ctx, uuid.MustParse(in.SheetID), in.Body.Version, in.Body.Comment)
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "returnMarksSheet", Method: http.MethodPost, Path: "/v1/marks-sheets/{sheetId}/return",
		Summary: "Send a sheet under review back to its lecturers, saying what to fix (BR-ASSESS-011)"}),
		func(ctx context.Context, in *DecideSheetInput) (*MarksSheetOutput, error) {
			v, err := svc.Return(ctx, uuid.MustParse(in.SheetID), in.Body.Version, in.Body.Comment)
			if err != nil {
				return nil, err
			}
			return &MarksSheetOutput{Body: toSheet(ctx, v)}, nil
		})

	huma.Register(api, op(huma.Operation{OperationID: "marksProgress", Method: http.MethodGet, Path: "/v1/marks-sheets",
		Summary: "Where a semester's marks are: each approved offering you teach or whose marks you read (A-19 progress board)"}),
		func(ctx context.Context, in *ProgressInput) (*ProgressOutput, error) {
			f := marks.ProgressFilter{Semester: uuid.MustParse(in.SemesterID), Mine: in.Mine, Status: in.Status}
			if in.DepartmentID != "" {
				d := uuid.MustParse(in.DepartmentID)
				f.Department = &d
			}
			ps, err := svc.Progress(ctx, f)
			if err != nil {
				return nil, err
			}
			out := &ProgressOutput{}
			out.Body.Items, out.Body.Counts = make([]ProgressRow, 0, len(ps)), map[string]int{}
			for _, p := range ps {
				r := ProgressRow{OfferingID: p.Offering.ID.String(), DepartmentID: p.Offering.DepartmentID.String(), CourseCode: p.Offering.CourseCode,
					Group: p.Offering.Group, Title: title(ctx, p.Offering), Status: p.Status, Returned: p.Returned}
				if p.SheetID != nil {
					r.SheetID = p.SheetID.String()
				}
				out.Body.Items = append(out.Body.Items, r)
				out.Body.Counts[p.Status]++
			}
			return out, nil
		})
}

func toSheet(ctx context.Context, v marks.View) MarksSheet {
	out := MarksSheet{ID: v.ID.String(), OfferingID: v.OfferingID.String(), SemesterID: v.SemesterID.String(), DepartmentID: v.DepartmentID.String(),
		CourseCode: v.CourseCode, Group: v.Group, Title: title(ctx, v.Offering), CAWeight: v.CAWeight, ExamWeight: v.ExamWeight,
		Status: string(v.Status), ReturnComment: v.ReturnComment, SubmittedAt: v.SubmittedAt, ApprovedAt: v.ApprovedAt,
		Items: make([]MarksItem, 0, len(v.Items)), Rows: make([]MarksRow, 0, len(v.Rows)), Problems: make([]MarksProblem, 0, len(v.Problems)),
		Graded: v.Graded, Decisions: make([]MarksDecision, 0, len(v.Decisions)), Version: v.Version,
		Summary: MarksSummary{Students: v.Summary.Students, Complete: v.Summary.Complete, Excused: v.Summary.Excused, Missing: v.Summary.Missing,
			Mean: v.Summary.Mean, Passed: v.Summary.Passed, ByGrade: v.Summary.ByGrade},
		Rights: MarksRights{Enter: v.Rights.Enter, Submit: v.Rights.Submit, Approve: v.Rights.Approve, Return: v.Rights.Return, Why: v.Rights.Why}}
	for _, it := range v.Items {
		out.Items = append(out.Items, MarksItem{Code: it.Code, Name: it.Name, Max: it.Max.String()})
	}
	for _, r := range v.Rows {
		row := MarksRow{StudentID: r.ID.String(), Matricule: r.Matricule, Name: r.Name, Cells: make([]MarksCell, 0, len(r.Cells)),
			Missing: r.Missing, Excused: r.Excused}
		for _, c := range r.Cells {
			cell := MarksCell{Item: c.Item, Flag: string(c.Flag)}
			if c.Score != nil {
				cell.Score = c.Score.String()
			}
			row.Cells = append(row.Cells, cell)
		}
		if r.CA != nil {
			row.CA = r.CA.String()
		}
		if r.Total != nil {
			row.Total = r.Total.String()
		}
		if r.Grade != nil {
			row.Grade, row.Outcome = r.Grade.Letter, r.Grade.Outcome
		}
		out.Rows = append(out.Rows, row)
	}
	for _, p := range v.Problems {
		out.Problems = append(out.Problems, MarksProblem{Code: p.Code, Params: p.Params})
	}
	for _, d := range v.Decisions {
		md := MarksDecision{Stage: string(d.Stage), Outcome: string(d.Outcome), At: d.At, Comment: d.Comment}
		if d.By != nil {
			md.By = d.By.String()
		}
		out.Decisions = append(out.Decisions, md)
	}
	return out
}

// title is the course's title in the caller's language.
func title(ctx context.Context, o marks.Offering) string {
	if lang(ctx) == "fr" && o.TitleFR != "" {
		return o.TitleFR
	}
	return o.TitleEN
}

func lang(ctx context.Context) string { return i18n.LocaleFrom(ctx) }

// marksTenths writes a mark kept in tenths: 755 → "75.5", 750 → "75".
func marksTenths(t int) string { return marks.Tenths(t).String() }
