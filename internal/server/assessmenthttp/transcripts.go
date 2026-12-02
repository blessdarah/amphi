package assessmenthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
)

const tagTranscripts = "Transcripts"

// ---------- wire types ----------

type TranscriptStudent struct {
	ID        string `json:"id" format:"uuid"`
	Matricule string `json:"matricule"`
	Name      string `json:"name"`
	Level     int    `json:"level"`
	Status    string `json:"status"`
}

type DocumentCourse struct {
	Code    string   `json:"code"`
	Title   string   `json:"title"`
	Credits int      `json:"credits"`
	Total   string   `json:"total,omitempty"`
	Grade   string   `json:"grade,omitempty"`
	Point   *float64 `json:"point,omitempty"`
	Outcome string   `json:"outcome" enum:"passed,compensated,failed,deferred"`
}

type DocumentSemester struct {
	SemesterID string           `json:"semesterId" format:"uuid"`
	Name       string           `json:"name"`
	Year       string           `json:"year" example:"2026/27"`
	Level      int              `json:"level"`
	Attempted  int              `json:"attempted"`
	Earned     int              `json:"earned"`
	GPA        *float64         `json:"gpa,omitempty"`
	Outcome    string           `json:"outcome"`
	Courses    []DocumentCourse `json:"courses"`
}

type DocumentContent struct {
	Name          string             `json:"name"`
	Matricule     string             `json:"matricule"`
	ProgrammeCode string             `json:"programmeCode"`
	Programme     string             `json:"programme"`
	Level         int                `json:"level"`
	Status        string             `json:"status"`
	Language      string             `json:"language" enum:"en,fr"`
	Semesters     []DocumentSemester `json:"semesters,omitempty" doc:"Transcripts: every published semester, as signed"`
	Attempted     int                `json:"attempted,omitempty"`
	Earned        int                `json:"earned,omitempty"`
	CGPA          *float64           `json:"cgpa,omitempty"`
}

type OfficialDocument struct {
	ID           string     `json:"id" format:"uuid"`
	Code         string     `json:"code" example:"7K3Q-92PD-X4MT" doc:"Checked without login at /v1/verify/documents/{code} (BR-LIFE-006)"`
	Status       string     `json:"status" enum:"valid,superseded,revoked" doc:"superseded: a grade on it changed since it was issued; the request is due a free reissue"`
	IssuedAt     time.Time  `json:"issuedAt"`
	IssuedBy     string     `json:"issuedBy" format:"uuid"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty"`
	RevokeReason string     `json:"revokeReason,omitempty"`
	ReplacedBy   string     `json:"replacedBy,omitempty" format:"uuid"`
	SupersededAt *time.Time `json:"supersededAt,omitempty"`
}

type DocumentRights struct {
	Issue   bool `json:"issue" doc:"No hold blocks the student's transcripts, and a transcript has published results to show"`
	Cancel  bool `json:"cancel"`
	Reissue bool `json:"reissue"`
}

type DocumentRequest struct {
	ID           string             `json:"id" format:"uuid"`
	Reference    string             `json:"reference" example:"TR-2027-000418"`
	Kind         string             `json:"kind" enum:"transcript,attestation"`
	Copies       int                `json:"copies"`
	Language     string             `json:"language" enum:"en,fr"`
	Status       string             `json:"status" enum:"requested,issued,cancelled"`
	Note         string             `json:"note,omitempty"`
	Student      TranscriptStudent  `json:"student"`
	Held         bool               `json:"held" doc:"A hold blocks the student's transcripts now (BR-FIN-002)"`
	RequestedAt  time.Time          `json:"requestedAt"`
	RequestedBy  string             `json:"requestedBy" format:"uuid"`
	DecidedAt    *time.Time         `json:"decidedAt,omitempty"`
	CancelReason string             `json:"cancelReason,omitempty"`
	Content      *DocumentContent   `json:"content,omitempty" doc:"What it would say if issued now; once issued, what it says"`
	Documents    []OfficialDocument `json:"documents,omitempty" doc:"Newest first: the one in force, then those it replaced"`
	Rights       *DocumentRights    `json:"rights,omitempty"`
	ReissueDue   bool               `json:"reissueDue,omitempty" doc:"A grade on its transcript changed: the Registry reissues it free (A-21)"`
	Version      int                `json:"version"`
}

type DocumentRequestOutput struct{ Body DocumentRequest }

type DocumentRequestsInput struct {
	Queue     string `query:"queue" enum:"open,held,issued,cancelled" doc:"open: waiting and not held"`
	StudentID string `query:"studentId" format:"uuid"`
}

type DocumentRequestsOutput struct {
	Body struct {
		Items []DocumentRequest `json:"items"`
	}
}

type DocumentRequestIDInput struct {
	RequestID string `path:"requestId" format:"uuid"`
}

type CreateDocumentRequestInput struct {
	Body struct {
		StudentID string `json:"studentId" format:"uuid"`
		Kind      string `json:"kind" enum:"transcript,attestation"`
		Copies    int    `json:"copies" minimum:"1" maximum:"10"`
		Language  string `json:"language" enum:"en,fr"`
		Note      string `json:"note,omitempty" maxLength:"500"`
	}
}

type DocumentVersionInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version int `json:"version" minimum:"1"`
	}
}

type DocumentReasonInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type ResitsInput struct {
	SemesterID string `query:"semesterId" required:"true" format:"uuid"`
}

type ResitStudentWire struct {
	StudentID string `json:"studentId" format:"uuid"`
	Matricule string `json:"matricule"`
	Name      string `json:"name"`
	Grade     string `json:"grade"`
	Total     string `json:"total,omitempty"`
}

type ResitCourseWire struct {
	OfferingID  string             `json:"offeringId" format:"uuid"`
	CourseCode  string             `json:"courseCode"`
	Group       string             `json:"group"`
	Title       string             `json:"title"`
	Credits     int                `json:"credits"`
	Fee         int64              `json:"fee" doc:"Per student, from the academic rules; 0: free"`
	Cap         string             `json:"cap,omitempty" doc:"The highest grade a resit gives"`
	Students    []ResitStudentWire `json:"students"`
	SheetID     string             `json:"sheetId,omitempty" format:"uuid" doc:"Its resit sheet, once opened"`
	SheetStatus string             `json:"sheetStatus,omitempty" enum:"draft,submitted,approved"`
}

type ResitsOutput struct {
	Body struct {
		Items []ResitCourseWire `json:"items"`
	}
}

// ---------- operations ----------

func transcriptOp(o huma.Operation) huma.Operation {
	o.Metadata = map[string]any{"module": "M16"}
	o.Tags = []string{tagTranscripts}
	o.Errors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	if o.Method == http.MethodPost && o.DefaultStatus == 0 {
		o.DefaultStatus = http.StatusOK
	}
	return o
}

// RegisterTranscripts adds the transcripts and resit list operations (M16, A-21) to api.
func RegisterTranscripts(api huma.API, svc *transcript.Service, res *results.Service) {
	huma.Register(api, resultsOp(huma.Operation{OperationID: "listResits", Method: http.MethodGet, Path: "/v1/resits",
		Summary: "A semester's resit list: each course a student failed and may resit, from the published results (BR-ASSESS-005)",
		Description: "Only students whose semester the jury left at resit, and only courses whose grade may resit under the rules. " +
			"The faculties whose results you read."}),
		func(ctx context.Context, in *ResitsInput) (*ResitsOutput, error) {
			cs, err := res.Resits(ctx, uuid.MustParse(in.SemesterID))
			if err != nil {
				return nil, err
			}
			out := &ResitsOutput{}
			out.Body.Items = make([]ResitCourseWire, 0, len(cs))
			for _, c := range cs {
				w := ResitCourseWire{OfferingID: c.OfferingID.String(), CourseCode: c.CourseCode, Group: c.Group, Title: courseTitle(ctx, c.Course),
					Credits: c.Credits, Fee: c.Fee, Cap: c.Cap, Students: make([]ResitStudentWire, 0, len(c.Students))}
				if c.SheetID != nil {
					w.SheetID, w.SheetStatus = c.SheetID.String(), string(c.SheetStatus)
				}
				for _, s := range c.Students {
					sw := ResitStudentWire{StudentID: s.ID.String(), Matricule: s.Matricule, Name: s.Name, Grade: s.Letter}
					if s.Total != nil {
						sw.Total = tenths(*s.Total)
					}
					w.Students = append(w.Students, sw)
				}
				out.Body.Items = append(out.Body.Items, w)
			}
			return out, nil
		})

	huma.Register(api, transcriptOp(huma.Operation{OperationID: "listDocumentRequests", Method: http.MethodGet, Path: "/v1/document-requests",
		Summary: "Requests for transcripts and attestations, newest first (the Registrar)"}),
		func(ctx context.Context, in *DocumentRequestsInput) (*DocumentRequestsOutput, error) {
			var student *uuid.UUID
			if in.StudentID != "" {
				id := uuid.MustParse(in.StudentID)
				student = &id
			}
			rows, err := svc.Requests(ctx, in.Queue, student)
			if err != nil {
				return nil, err
			}
			out := &DocumentRequestsOutput{}
			out.Body.Items = make([]DocumentRequest, 0, len(rows))
			for _, r := range rows {
				w := toDocumentRequest(r.Request, r.Student)
				w.Held = r.Held
				out.Body.Items = append(out.Body.Items, w)
			}
			return out, nil
		})

	huma.Register(api, transcriptOp(huma.Operation{OperationID: "createDocumentRequest", Method: http.MethodPost, Path: "/v1/document-requests",
		DefaultStatus: http.StatusCreated, Summary: "Record a request for a transcript or an attestation (the Registrar)"}),
		func(ctx context.Context, in *CreateDocumentRequestInput) (*DocumentRequestOutput, error) {
			v, err := svc.Create(ctx, transcript.NewRequestInput{Student: uuid.MustParse(in.Body.StudentID), Kind: transcript.Kind(in.Body.Kind),
				Copies: in.Body.Copies, Language: in.Body.Language, Note: in.Body.Note})
			return requestOut(ctx, v, err)
		})

	huma.Register(api, transcriptOp(huma.Operation{OperationID: "getDocumentRequest", Method: http.MethodGet, Path: "/v1/document-requests/{requestId}",
		Summary: "One request: what it would say if issued now, or what it says, and its documents"}),
		func(ctx context.Context, in *DocumentRequestIDInput) (*DocumentRequestOutput, error) {
			v, err := svc.Get(ctx, uuid.MustParse(in.RequestID))
			return requestOut(ctx, v, err)
		})

	huma.Register(api, transcriptOp(huma.Operation{OperationID: "issueDocument", Method: http.MethodPost, Path: "/v1/document-requests/{requestId}/issue",
		Summary: "Issue the document: what it says is frozen, with a new verification code (BR-LIFE-006)",
		Description: "`transcripts.held` (409): a hold blocks the student's transcripts (BR-FIN-002). `transcripts.no_results` (409): " +
			"a transcript needs published results."}),
		func(ctx context.Context, in *DocumentVersionInput) (*DocumentRequestOutput, error) {
			v, err := svc.Issue(ctx, uuid.MustParse(in.RequestID), in.Body.Version)
			return requestOut(ctx, v, err)
		})

	huma.Register(api, transcriptOp(huma.Operation{OperationID: "cancelDocumentRequest", Method: http.MethodPost, Path: "/v1/document-requests/{requestId}/cancel",
		Summary: "Cancel a request that isn't issued, saying why"}),
		func(ctx context.Context, in *DocumentReasonInput) (*DocumentRequestOutput, error) {
			v, err := svc.Cancel(ctx, uuid.MustParse(in.RequestID), in.Body.Version, in.Body.Reason)
			return requestOut(ctx, v, err)
		})

	huma.Register(api, transcriptOp(huma.Operation{OperationID: "reissueDocument", Method: http.MethodPost, Path: "/v1/document-requests/{requestId}/reissue",
		Summary:     "Reissue an issued document from the results as they are now; the old one is revoked (BR-LIFE-006)",
		Description: "The old code then checks as revoked. `transcripts.held` (409) as for issuing."}),
		func(ctx context.Context, in *DocumentReasonInput) (*DocumentRequestOutput, error) {
			v, err := svc.Reissue(ctx, uuid.MustParse(in.RequestID), in.Body.Version, in.Body.Reason)
			return requestOut(ctx, v, err)
		})
}

func requestOut(ctx context.Context, v transcript.View, err error) (*DocumentRequestOutput, error) {
	if err != nil {
		return nil, err
	}
	w := toDocumentRequest(v.Request, v.Student)
	w.Held = v.Held
	if v.Content.Name != "" {
		c := toContent(ctx, v.Content)
		w.Content = &c
	}
	for _, d := range v.Documents {
		od := OfficialDocument{ID: d.ID.String(), Code: d.Code, Status: string(d.Status), IssuedAt: d.IssuedAt, IssuedBy: d.IssuedBy.String(),
			RevokedAt: d.RevokedAt, RevokeReason: d.RevokeReason, SupersededAt: d.SupersededAt}
		if d.ReplacedBy != nil {
			od.ReplacedBy = d.ReplacedBy.String()
		}
		w.Documents = append(w.Documents, od)
	}
	w.Rights = &DocumentRights{Issue: v.Rights.Issue, Cancel: v.Rights.Cancel, Reissue: v.Rights.Reissue}
	return &DocumentRequestOutput{Body: w}, nil
}

func toDocumentRequest(r transcript.Request, s transcript.Student) DocumentRequest {
	return DocumentRequest{ID: r.ID.String(), Reference: r.Reference, Kind: string(r.Kind), Copies: r.Copies, Language: r.Language,
		Status: string(r.Status), Note: r.Note, RequestedAt: r.RequestedAt, RequestedBy: r.RequestedBy.String(), DecidedAt: r.DecidedAt,
		CancelReason: r.CancelReason, ReissueDue: r.ReissueDue, Version: r.Version,
		Student: TranscriptStudent{ID: s.ID.String(), Matricule: s.Matricule, Name: s.Name, Level: s.Level, Status: s.Status}}
}

// toContent writes a document's content in its own language, or the caller's.
func toContent(ctx context.Context, c transcript.Content) DocumentContent {
	fr := c.Language == "fr" || (c.Language == "" && lang(ctx) == "fr")
	pick := func(en, f string) string {
		if fr && f != "" {
			return f
		}
		return en
	}
	out := DocumentContent{Name: c.Name, Matricule: c.Matricule, ProgrammeCode: c.ProgrammeCode, Programme: pick(c.ProgrammeEN, c.ProgrammeFR),
		Level: c.Level, Status: c.Status, Language: c.Language, Attempted: c.Attempted, Earned: c.Earned, CGPA: c.CGPA}
	for _, s := range c.Semesters {
		ds := DocumentSemester{SemesterID: s.SemesterID.String(), Name: pick(s.NameEN, s.NameFR), Year: s.Year, Level: s.Level,
			Attempted: s.Attempted, Earned: s.Earned, GPA: s.GPA, Outcome: s.Outcome, Courses: make([]DocumentCourse, 0, len(s.Courses))}
		for _, co := range s.Courses {
			dc := DocumentCourse{Code: co.Code, Title: pick(co.TitleEN, co.TitleFR), Credits: co.Credits, Grade: co.Letter, Point: co.Point,
				Outcome: co.Outcome}
			if co.Total != nil {
				dc.Total = tenths(*co.Total)
			}
			ds.Courses = append(ds.Courses, dc)
		}
		out.Semesters = append(out.Semesters, ds)
	}
	return out
}

// VerifyHandler checks a document's verification code without sign-in (BR-LIFE-006): a valid
// document says what it says; a revoked one says only that it was revoked, and when.
func VerifyHandler(s *transcript.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, err := s.Verify(r.Context(), r.PathValue("code"))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if errors.Is(err, transcript.ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"result": "not_found"})
			return
		}
		if err != nil {
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		out := map[string]any{"result": d.Status, "kind": d.Kind, "code": d.Code, "issuedOn": d.IssuedAt.UTC().Format(time.DateOnly)}
		if d.Status == transcript.DocValid {
			out["document"] = toContent(r.Context(), d.Content)
		} else if d.RevokedAt != nil {
			out["revokedOn"] = d.RevokedAt.UTC().Format(time.DateOnly)
		} else if d.SupersededAt != nil { // a grade on it changed since: the holder asks for the reissue
			out["supersededOn"] = d.SupersededAt.UTC().Format(time.DateOnly)
		}
		_ = json.NewEncoder(w).Encode(out)
	})
}
