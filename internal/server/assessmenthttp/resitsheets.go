package assessmenthttp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
)

const tagResitSheets = "Resit sheets"

// ---------- wire types ----------

type ResitLineWire struct {
	StudentID  string `json:"studentId" format:"uuid"`
	Matricule  string `json:"matricule"`
	Name       string `json:"name"`
	FirstTotal string `json:"firstTotal" doc:"Out of 100, as published"`
	FirstGrade string `json:"firstGrade"`
	CA         string `json:"ca" doc:"Carried over when the resit replaces the exam"`
	Mark       string `json:"mark,omitempty" doc:"As entered, out of markMax"`
	Absent     bool   `json:"absent,omitempty" doc:"ABS: the first mark stands"`
	Recorded   string `json:"recorded,omitempty" doc:"The course mark it gives, capped"`
	Capped     bool   `json:"capped,omitempty" doc:"The real mark was above the cap"`
}

type ResitRightsWire struct {
	Enter   bool   `json:"enter"`
	Submit  bool   `json:"submit"`
	Approve bool   `json:"approve"`
	Return  bool   `json:"return"`
	Why     string `json:"why,omitempty" enum:"own_marks" doc:"Why approving isn't yours: you entered marks (BR-ACCESS-001)"`
}

type ResitSheetWire struct {
	ID            string            `json:"id" format:"uuid"`
	SemesterID    string            `json:"semesterId" format:"uuid"`
	OfferingID    string            `json:"offeringId" format:"uuid"`
	DepartmentID  string            `json:"departmentId" format:"uuid"`
	CourseCode    string            `json:"courseCode"`
	Title         string            `json:"title"`
	Mode          string            `json:"mode" enum:"replace_exam,replace_mark" doc:"What a resit replaces, from the academic rules"`
	MarkMax       string            `json:"markMax" doc:"The exam's weight, or 100"`
	Cap           string            `json:"cap,omitempty"`
	CapTotal      string            `json:"capTotal,omitempty" doc:"The highest course mark a resit records"`
	Status        string            `json:"status" enum:"draft,submitted,approved"`
	ReturnComment string            `json:"returnComment,omitempty"`
	SubmittedAt   *time.Time        `json:"submittedAt,omitempty"`
	ApprovedAt    *time.Time        `json:"approvedAt,omitempty"`
	Lines         []ResitLineWire   `json:"lines,omitempty"`
	Names         map[string]string `json:"names,omitempty" doc:"Staff named on the sheet, by user id"`
	Rights        ResitRightsWire   `json:"rights"`
	Version       int               `json:"version"`
}

type ResitSheetOutput struct{ Body ResitSheetWire }

type ResitSheetsInput struct {
	SemesterID string `query:"semesterId" required:"true" format:"uuid"`
}

type ResitSheetsOutput struct {
	Body struct {
		Items []ResitSheetWire `json:"items"`
	}
}

type OpenResitSheetInput struct {
	Body struct {
		SemesterID string `json:"semesterId" format:"uuid"`
		OfferingID string `json:"offeringId" format:"uuid" doc:"A course on the semester's resit list"`
	}
}

type ResitSheetIDInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
}

type ResitEntryWire struct {
	StudentID string `json:"studentId" format:"uuid"`
	Mark      string `json:"mark,omitempty" example:"78" doc:"One decimal at most; empty with no flag clears it"`
	Flag      string `json:"flag,omitempty" enum:"ABS"`
}

type ResitMarksInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Entries []ResitEntryWire `json:"entries" minItems:"1" maxItems:"500"`
	}
}

type ResitVersionInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Version int `json:"version" minimum:"1"`
	}
}

type ResitReturnInput struct {
	SheetID string `path:"sheetId" format:"uuid"`
	Body    struct {
		Version int    `json:"version" minimum:"1"`
		Comment string `json:"comment" minLength:"1" maxLength:"2000"`
	}
}

// ---------- operations ----------

func resitOp(o huma.Operation) huma.Operation {
	o = resultsOp(o)
	o.Tags = []string{tagResitSheets}
	return o
}

// RegisterResitSheets adds the resit sheet operations (M15, A-21) to api.
func RegisterResitSheets(api huma.API, svc *results.Service) {
	huma.Register(api, resitOp(huma.Operation{OperationID: "listResitSheets", Method: http.MethodGet, Path: "/v1/resit-sheets",
		Summary: "A semester's resit sheets you teach or read, by course code (A-21)"}),
		func(ctx context.Context, in *ResitSheetsInput) (*ResitSheetsOutput, error) {
			vs, err := svc.ResitSheets(ctx, uuid.MustParse(in.SemesterID))
			if err != nil {
				return nil, err
			}
			out := &ResitSheetsOutput{}
			out.Body.Items = make([]ResitSheetWire, 0, len(vs))
			for _, v := range vs {
				out.Body.Items = append(out.Body.Items, toResitSheet(ctx, v))
			}
			return out, nil
		})

	huma.Register(api, resitOp(huma.Operation{OperationID: "openResitSheet", Method: http.MethodPost, Path: "/v1/resit-sheets",
		DefaultStatus: http.StatusCreated,
		Summary:       "Open a course's resit sheet with the students who resit it (its lecturers)",
		Description: "`resits.not_on_list` (404): nobody resits the course this semester. `resits.already_open` (409). " +
			"`resits.not_lecturer` (403). `resits.no_rules` (409). The mode, maximum and cap come from the academic rules in force."}),
		func(ctx context.Context, in *OpenResitSheetInput) (*ResitSheetOutput, error) {
			v, err := svc.OpenResitSheet(ctx, uuid.MustParse(in.Body.SemesterID), uuid.MustParse(in.Body.OfferingID))
			if err != nil {
				return nil, err
			}
			return &ResitSheetOutput{Body: toResitSheet(ctx, v)}, nil
		})

	huma.Register(api, resitOp(huma.Operation{OperationID: "getResitSheet", Method: http.MethodGet, Path: "/v1/resit-sheets/{sheetId}",
		Summary: "A resit sheet: each student's first mark, resit mark and the mark it records, capped"}),
		func(ctx context.Context, in *ResitSheetIDInput) (*ResitSheetOutput, error) {
			v, err := svc.GetResitSheet(ctx, uuid.MustParse(in.SheetID))
			if err != nil {
				return nil, err
			}
			return &ResitSheetOutput{Body: toResitSheet(ctx, v)}, nil
		})

	huma.Register(api, resitOp(huma.Operation{OperationID: "enterResitMarks", Method: http.MethodPost, Path: "/v1/resit-sheets/{sheetId}/marks",
		Summary:     "Enter resit marks on a draft (its lecturers); ABS leaves the first mark",
		Description: "No version: lecturers enter at the same time. `resits.out_of_range` (422). `resits.unknown_student` (422)."}),
		func(ctx context.Context, in *ResitMarksInput) (*ResitSheetOutput, error) {
			entries := make([]results.ResitEntry, 0, len(in.Body.Entries))
			for _, e := range in.Body.Entries {
				id, err := uuid.Parse(e.StudentID)
				if err != nil {
					return nil, huma.Error422UnprocessableEntity("studentId: a uuid")
				}
				re := results.ResitEntry{Student: id, Absent: e.Flag == "ABS"}
				if m := strings.TrimSpace(e.Mark); m != "" && !re.Absent {
					t, ok := marks.ParseTenths(m)
					if !ok {
						return nil, huma.Error422UnprocessableEntity("mark: a mark to a tenth")
					}
					n := int(t)
					re.Mark = &n
				}
				entries = append(entries, re)
			}
			v, err := svc.EnterResitMarks(ctx, uuid.MustParse(in.SheetID), entries)
			if err != nil {
				return nil, err
			}
			return &ResitSheetOutput{Body: toResitSheet(ctx, v)}, nil
		})

	huma.Register(api, resitOp(huma.Operation{OperationID: "submitResitSheet", Method: http.MethodPost, Path: "/v1/resit-sheets/{sheetId}/submit",
		Summary: "Send a complete sheet to the HOD (its lecturers)", Description: "`resits.incomplete` (409): a student has no mark and isn't ABS."}),
		func(ctx context.Context, in *ResitVersionInput) (*ResitSheetOutput, error) {
			v, err := svc.SubmitResitSheet(ctx, uuid.MustParse(in.SheetID), in.Body.Version)
			if err != nil {
				return nil, err
			}
			return &ResitSheetOutput{Body: toResitSheet(ctx, v)}, nil
		})

	huma.Register(api, resitOp(huma.Operation{OperationID: "returnResitSheet", Method: http.MethodPost, Path: "/v1/resit-sheets/{sheetId}/return",
		Summary: "Send a submitted sheet back to its lecturers, with why (the HOD)"}),
		func(ctx context.Context, in *ResitReturnInput) (*ResitSheetOutput, error) {
			v, err := svc.ReturnResitSheet(ctx, uuid.MustParse(in.SheetID), in.Body.Version, in.Body.Comment)
			if err != nil {
				return nil, err
			}
			return &ResitSheetOutput{Body: toResitSheet(ctx, v)}, nil
		})

	huma.Register(api, resitOp(huma.Operation{OperationID: "approveResitSheet", Method: http.MethodPost, Path: "/v1/resit-sheets/{sheetId}/approve",
		Summary: "Approve a sheet (the HOD): each resit mark, capped, is recorded in the student's published results",
		Description: "`resits.own_marks` (403): you entered marks on it (BR-ACCESS-001). Each student's GPA, credits and outcome are " +
			"recomputed and the change is logged with the grade changes (kind resit); ABS leaves the first mark."}),
		func(ctx context.Context, in *ResitVersionInput) (*ResitSheetOutput, error) {
			v, err := svc.ApproveResitSheet(ctx, uuid.MustParse(in.SheetID), in.Body.Version)
			if err != nil {
				return nil, err
			}
			return &ResitSheetOutput{Body: toResitSheet(ctx, v)}, nil
		})
}

func toResitSheet(ctx context.Context, v results.ResitSheetView) ResitSheetWire {
	out := ResitSheetWire{ID: v.ID.String(), SemesterID: v.SemesterID.String(), OfferingID: v.OfferingID.String(), DepartmentID: v.DepartmentID.String(),
		CourseCode: v.CourseCode, Title: courseTitle(ctx, v.Course), Mode: string(v.Mode), MarkMax: tenths(v.MarkMax), Cap: v.Cap,
		Status: string(v.Status), ReturnComment: v.ReturnComment, SubmittedAt: v.SubmittedAt, ApprovedAt: v.ApprovedAt, Version: v.Version,
		Rights: ResitRightsWire{Enter: v.Rights.Enter, Submit: v.Rights.Submit, Approve: v.Rights.Approve, Return: v.Rights.Return, Why: v.Rights.Why}}
	if v.CapTotal != nil {
		out.CapTotal = tenths(*v.CapTotal)
	}
	for _, l := range v.Lines {
		st := v.Students[l.StudentID]
		w := ResitLineWire{StudentID: l.StudentID.String(), Matricule: st.Matricule, Name: st.Name, FirstTotal: tenths(l.FirstTotal),
			FirstGrade: l.FirstGrade, CA: tenths(l.CA), Absent: l.Absent, Capped: v.Capped(l)}
		if l.Mark != nil {
			w.Mark = tenths(*l.Mark)
		}
		if r := v.Recorded(l); r != nil {
			w.Recorded = tenths(*r)
		}
		out.Lines = append(out.Lines, w)
	}
	if len(v.Names) > 0 {
		out.Names = make(map[string]string, len(v.Names))
		for id, n := range v.Names {
			out.Names[id.String()] = n
		}
	}
	return out
}
