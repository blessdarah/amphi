package lifecyclehttp

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/lifecycle/student"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/spreadsheet"
)

// ---------- wire types ----------

type Candidate struct {
	ID                  string  `json:"id" format:"uuid"`
	Reference           string  `json:"reference"`
	FamilyName          string  `json:"familyName"`
	GivenNames          string  `json:"givenNames"`
	DateOfBirth         string  `json:"dateOfBirth" format:"date"`
	PlaceOfBirth        string  `json:"placeOfBirth,omitempty"`
	Sex                 string  `json:"sex,omitempty"`
	Nationality         string  `json:"nationality,omitempty"`
	Email               string  `json:"email"`
	Phone               string  `json:"phone,omitempty"`
	ProgrammeID         string  `json:"programmeId" format:"uuid"`
	CurriculumVersionID *string `json:"curriculumVersionId,omitempty" format:"uuid"`
	Level               int     `json:"level"`
	Category            string  `json:"category"`
	EntryYear           int     `json:"entryYear"`
	Status              string  `json:"status" enum:"ready,matriculated,removed"`
	Matricule           string  `json:"matricule,omitempty"`
	StudentID           *string `json:"studentId,omitempty" format:"uuid"`
	PersonID            *string `json:"personId,omitempty" format:"uuid" doc:"Set when admissions sent them: matriculation reuses their account"`
	LastError           string  `json:"lastError,omitempty" doc:"The error code of the last failed attempt"`
	Version             int     `json:"version"`
}

type CandidateBody struct {
	Reference           string  `json:"reference,omitempty" maxLength:"40" doc:"Required when adding; ignored when editing"`
	FamilyName          string  `json:"familyName" minLength:"1" maxLength:"100"`
	GivenNames          string  `json:"givenNames" minLength:"1" maxLength:"100"`
	DateOfBirth         string  `json:"dateOfBirth" format:"date"`
	PlaceOfBirth        string  `json:"placeOfBirth,omitempty" maxLength:"100"`
	Sex                 string  `json:"sex,omitempty" maxLength:"1"`
	Nationality         string  `json:"nationality,omitempty" maxLength:"60"`
	Email               string  `json:"email" format:"email"`
	Phone               string  `json:"phone,omitempty" maxLength:"20"`
	ProgrammeID         string  `json:"programmeId" format:"uuid"`
	CurriculumVersionID *string `json:"curriculumVersionId,omitempty" format:"uuid" doc:"Default: the version in force for the entry year"`
	Level               int     `json:"level" minimum:"100"`
	Category            string  `json:"category" minLength:"1" maxLength:"40"`
	EntryYear           int     `json:"entryYear" minimum:"1950"`
}

func (b CandidateBody) input() (student.CandidateInput, error) {
	dob, err := time.Parse(time.DateOnly, b.DateOfBirth)
	if err != nil {
		return student.CandidateInput{}, huma.Error422UnprocessableEntity("dateOfBirth")
	}
	return student.CandidateInput{Reference: b.Reference, FamilyName: b.FamilyName, GivenNames: b.GivenNames, DateOfBirth: dob,
		PlaceOfBirth: b.PlaceOfBirth, Sex: b.Sex, Nationality: b.Nationality, Email: b.Email, Phone: b.Phone,
		ProgrammeID: must(b.ProgrammeID), CurriculumVersionID: optID(b.CurriculumVersionID), Level: b.Level, Category: b.Category, EntryYear: b.EntryYear}, nil
}

type StudentRow struct {
	ID          string `json:"id" format:"uuid"`
	Matricule   string `json:"matricule"`
	FamilyName  string `json:"familyName"`
	GivenNames  string `json:"givenNames"`
	ProgrammeID string `json:"programmeId" format:"uuid"`
	FacultyID   string `json:"facultyId" format:"uuid"`
	Level       int    `json:"level"`
	Category    string `json:"category"`
	Status      string `json:"status"`
	Origin      string `json:"origin"`
}

type StudentRecord struct {
	ID                  string          `json:"id" format:"uuid"`
	Matricule           string          `json:"matricule"`
	FamilyName          string          `json:"familyName"`
	GivenNames          string          `json:"givenNames"`
	DateOfBirth         *string         `json:"dateOfBirth,omitempty" format:"date"`
	PlaceOfBirth        string          `json:"placeOfBirth,omitempty"`
	Sex                 string          `json:"sex,omitempty"`
	Nationality         string          `json:"nationality,omitempty"`
	ProgrammeID         string          `json:"programmeId" format:"uuid"`
	CurriculumVersionID string          `json:"curriculumVersionId" format:"uuid"`
	FacultyID           string          `json:"facultyId" format:"uuid"`
	Level               int             `json:"level"`
	Category            string          `json:"category"`
	Status              string          `json:"status"`
	Origin              string          `json:"origin"`
	EntryYear           *int            `json:"entryYear,omitempty"`
	Phone               string          `json:"phone,omitempty"`
	PhoneVerified       bool            `json:"phoneVerified" doc:"False until the OTP flow exists: nothing relies on this number for sign-in or recovery"`
	Email               string          `json:"email,omitempty"`
	Address             string          `json:"address,omitempty"`
	EmergencyName       string          `json:"emergencyName,omitempty"`
	EmergencyPhone      string          `json:"emergencyPhone,omitempty"`
	History             []HistoryRecord `json:"history"`
	Version             int             `json:"version"`
}

type HistoryRecord struct {
	Kind        string    `json:"kind" enum:"transfer,readmission"`
	ProgrammeID string    `json:"programmeId" format:"uuid"`
	FacultyID   string    `json:"facultyId" format:"uuid"`
	Level       int       `json:"level"`
	Reason      string    `json:"reason,omitempty"`
	RecordedAt  time.Time `json:"recordedAt"`
}

type Requirement struct {
	ID       string `json:"id" format:"uuid"`
	Code     string `json:"code"`
	NameEN   string `json:"nameEn"`
	NameFR   string `json:"nameFr"`
	Required bool   `json:"required"`
	Active   bool   `json:"active"`
	Version  int    `json:"version"`
}

type Document struct {
	ID            string     `json:"id" format:"uuid"`
	StudentID     string     `json:"studentId" format:"uuid"`
	RequirementID string     `json:"requirementId" format:"uuid"`
	FileID        string     `json:"fileId" format:"uuid"`
	Status        string     `json:"status"`
	RejectReason  string     `json:"rejectReason,omitempty"`
	ReviewedAt    *time.Time `json:"reviewedAt,omitempty"`
	Version       int        `json:"version"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type ChecklistItem struct {
	Requirement Requirement `json:"requirement"`
	Document    *Document   `json:"document,omitempty" doc:"Absent: still to submit"`
}

type QueuedDocument struct {
	Document
	Matricule       string `json:"matricule"`
	Name            string `json:"name"`
	RequirementCode string `json:"requirementCode"`
	RequirementName string `json:"requirementName" doc:"In the caller's language"`
}

type Correction struct {
	ID          string     `json:"id" format:"uuid"`
	StudentID   string     `json:"studentId" format:"uuid"`
	Field       string     `json:"field"`
	OldValue    string     `json:"oldValue"`
	NewValue    string     `json:"newValue"`
	Reason      string     `json:"reason,omitempty"`
	ProofFileID string     `json:"proofFileId" format:"uuid"`
	Status      string     `json:"status"`
	Note        string     `json:"note,omitempty"`
	DecidedAt   *time.Time `json:"decidedAt,omitempty"`
	Version     int        `json:"version"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type StatusRequest struct {
	ID             string     `json:"id" format:"uuid"`
	StudentID      string     `json:"studentId" format:"uuid"`
	Kind           string     `json:"kind"`
	Reason         string     `json:"reason"`
	EffectiveOn    string     `json:"effectiveOn" format:"date"`
	UntilOn        *string    `json:"untilOn,omitempty" format:"date"`
	EvidenceFileID *string    `json:"evidenceFileId,omitempty" format:"uuid"`
	ToProgrammeID  *string    `json:"toProgrammeId,omitempty" format:"uuid"`
	ToLevel        *int       `json:"toLevel,omitempty"`
	Status         string     `json:"status"`
	DecisionNote   string     `json:"decisionNote,omitempty"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
	RecordedAt     *time.Time `json:"recordedAt,omitempty"`
	Version        int        `json:"version"`
	CreatedAt      time.Time  `json:"createdAt"`
}

type StatusRequestBody struct {
	Kind           string  `json:"kind" enum:"defer,withdraw,return,suspend,reinstate,exclude,transfer" doc:"Students may ask for defer, withdraw or return"`
	Reason         string  `json:"reason" minLength:"1" maxLength:"500"`
	EffectiveOn    string  `json:"effectiveOn" format:"date"`
	UntilOn        *string `json:"untilOn,omitempty" format:"date"`
	EvidenceFileID *string `json:"evidenceFileId,omitempty" format:"uuid"`
	ToProgrammeID  *string `json:"toProgrammeId,omitempty" format:"uuid" doc:"For a transfer"`
	ToCurriculumID *string `json:"toCurriculumId,omitempty" format:"uuid"`
	ToLevel        *int    `json:"toLevel,omitempty" minimum:"100"`
}

func (b StatusRequestBody) input() (student.RequestInput, error) {
	on, err := time.Parse(time.DateOnly, b.EffectiveOn)
	if err != nil {
		return student.RequestInput{}, huma.Error422UnprocessableEntity("effectiveOn")
	}
	until, err := optDate(b.UntilOn)
	if err != nil {
		return student.RequestInput{}, err
	}
	return student.RequestInput{Kind: student.RequestKind(b.Kind), Reason: b.Reason, EffectiveOn: on, UntilOn: until, EvidenceFileID: optID(b.EvidenceFileID),
		ToProgrammeID: optID(b.ToProgrammeID), ToCurriculumID: optID(b.ToCurriculumID), ToLevel: b.ToLevel}, nil
}

type (
	idInput struct {
		ID string `path:"id" format:"uuid"`
	}
	versionInput struct {
		ID   string `path:"id" format:"uuid"`
		Body struct {
			Version int `json:"version" minimum:"1"`
		}
	}
	decisionInput struct {
		ID   string `path:"id" format:"uuid"`
		Body struct {
			Version  int    `json:"version" minimum:"1"`
			Decision string `json:"decision" enum:"approve,reject,ask,return"`
			Note     string `json:"note,omitempty" maxLength:"500"`
		}
	}
	idsInput struct {
		Body struct {
			CandidateIDs []string `json:"candidateIds" minItems:"1" maxItems:"200"`
		}
	}
	importInput struct {
		DryRun     bool `query:"dryRun" default:"false" doc:"Check every row and report, without saving anything"`
		SkipErrors bool `query:"skipErrors" default:"false" doc:"Migration only: import the good rows and report the rest"`
		RawBody    huma.MultipartFormFiles[struct {
			File huma.FormFile `form:"file" required:"true" contentType:"text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,application/octet-stream"`
		}]
	}
	studentImportRowError struct {
		Row     int            `json:"row"`
		Column  string         `json:"column,omitempty"`
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Params  map[string]any `json:"params,omitempty"`
	}
	studentImportItem struct {
		Row  int    `json:"row"`
		ID   string `json:"id" format:"uuid"`
		Code string `json:"code"`
	}
	importOutput struct {
		Status int
		Body   struct {
			DryRun   bool                    `json:"dryRun"`
			RowsRead int                     `json:"rowsRead"`
			Created  int                     `json:"created"`
			Skipped  int                     `json:"skipped"`
			Items    []studentImportItem     `json:"items"`
			Errors   []studentImportRowError `json:"errors"`
		}
	}
	templateOutput struct {
		ContentType        string `header:"Content-Type"`
		ContentDisposition string `header:"Content-Disposition"`
		Body               []byte
	}
	items[T any] struct {
		Body struct {
			Items []T    `json:"items"`
			Next  string `json:"next,omitempty" doc:"Pass as after for the next page"`
		}
	}
	one[T any]  struct{ Body T }
	noContent   struct{}
	previewItem struct {
		CandidateID string `json:"candidateId" format:"uuid"`
		Reference   string `json:"reference"`
		Matricule   string `json:"matricule,omitempty" doc:"Expected, not reserved: a concurrent batch may take it"`
		Readmission bool   `json:"readmission" doc:"The person has a record: their matricule is reused"`
		Problem     string `json:"problem,omitempty"`
		Message     string `json:"message,omitempty"`
	}
	batchItem struct {
		CandidateID string  `json:"candidateId" format:"uuid"`
		Reference   string  `json:"reference"`
		Outcome     string  `json:"outcome" enum:"matriculated,readmitted,already,failed"`
		Matricule   string  `json:"matricule,omitempty"`
		StudentID   *string `json:"studentId,omitempty" format:"uuid"`
		InviteSent  bool    `json:"inviteSent"`
		Problem     string  `json:"problem,omitempty"`
		Message     string  `json:"message,omitempty"`
	}
	fileURL struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
)

// ---------- mapping ----------

func must(s string) uuid.UUID { id, _ := uuid.Parse(s); return id } // the schema checked the format

func optID(s *string) *uuid.UUID {
	if s == nil || *s == "" {
		return nil
	}
	id := must(*s)
	return &id
}

func optDate(s *string) (*time.Time, error) {
	if s == nil || *s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, *s)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("date")
	}
	return &t, nil
}

func idStr(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

func dateStr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}

func problem(ctx context.Context, err error) (string, string) {
	if err == nil {
		return "", ""
	}
	code := string(apperr.CodeInternal)
	var e *apperr.Error
	if errors.As(err, &e) {
		code = string(e.Code)
	}
	return code, i18n.T(i18n.LocaleFrom(ctx), code)
}

func toCandidate(c student.Candidate) Candidate {
	return Candidate{ID: c.ID.String(), Reference: c.Reference, FamilyName: c.FamilyName, GivenNames: c.GivenNames, DateOfBirth: c.DateOfBirth.Format(time.DateOnly),
		PlaceOfBirth: c.PlaceOfBirth, Sex: c.Sex, Nationality: c.Nationality, Email: c.Email, Phone: c.Phone, ProgrammeID: c.ProgrammeID.String(),
		CurriculumVersionID: idStr(c.CurriculumVersionID), Level: c.Level, Category: c.Category, EntryYear: c.EntryYear, Status: string(c.Status),
		Matricule: c.Matricule, StudentID: idStr(c.StudentID), PersonID: idStr(c.PersonID), LastError: c.LastError, Version: c.Version}
}

func toRecord(p student.Profile) StudentRecord {
	st := p.Student
	out := StudentRecord{ID: st.ID.String(), Matricule: st.Matricule, FamilyName: p.Person.FamilyName, GivenNames: p.Person.GivenNames, DateOfBirth: dateStr(p.Person.DateOfBirth),
		PlaceOfBirth: p.Person.PlaceOfBirth, Sex: p.Person.Sex, Nationality: p.Person.Nationality, ProgrammeID: st.ProgrammeID.String(),
		CurriculumVersionID: st.CurriculumVersionID.String(), FacultyID: st.FacultyID.String(), Level: st.Level, Category: st.Category, Status: string(st.Status),
		Origin: string(st.Origin), EntryYear: st.EntryYear, Phone: st.Contact.Phone, PhoneVerified: st.Contact.PhoneVerified, Email: st.Contact.Email,
		Address: st.Contact.Address, EmergencyName: st.Contact.EmergencyName, EmergencyPhone: st.Contact.EmergencyPhone, History: []HistoryRecord{}, Version: st.Version}
	for _, h := range p.History {
		out.History = append(out.History, HistoryRecord{Kind: h.Kind, ProgrammeID: h.ProgrammeID.String(), FacultyID: h.FacultyID.String(), Level: h.Level, Reason: h.Reason, RecordedAt: h.RecordedAt})
	}
	return out
}

func toRequirement(r student.Requirement) Requirement {
	return Requirement{ID: r.ID.String(), Code: r.Code, NameEN: r.NameEN, NameFR: r.NameFR, Required: r.Required, Active: r.Active, Version: r.Version}
}

func toDocument(d student.Submission) Document {
	return Document{ID: d.ID.String(), StudentID: d.StudentID.String(), RequirementID: d.RequirementID.String(), FileID: d.FileID.String(), Status: string(d.Status),
		RejectReason: d.RejectReason, ReviewedAt: d.ReviewedAt, Version: d.Version, UpdatedAt: d.UpdatedAt}
}

func toCorrection(c student.Correction) Correction {
	return Correction{ID: c.ID.String(), StudentID: c.StudentID.String(), Field: c.Field, OldValue: c.OldValue, NewValue: c.NewValue, Reason: c.Reason,
		ProofFileID: c.ProofFileID.String(), Status: string(c.Status), Note: c.Note, DecidedAt: c.DecidedAt, Version: c.Version, CreatedAt: c.CreatedAt}
}

func toRequest(r student.StatusRequest) StatusRequest {
	return StatusRequest{ID: r.ID.String(), StudentID: r.StudentID.String(), Kind: string(r.Kind), Reason: r.Reason, EffectiveOn: r.EffectiveOn.Format(time.DateOnly),
		UntilOn: dateStr(r.UntilOn), EvidenceFileID: idStr(r.EvidenceFileID), ToProgrammeID: idStr(r.ToProgrammeID), ToLevel: r.ToLevel, Status: string(r.Status),
		DecisionNote: r.DecisionNote, DecidedAt: r.DecidedAt, RecordedAt: r.RecordedAt, Version: r.Version, CreatedAt: r.CreatedAt}
}

func mapAll[A, B any](in []A, f func(A) B) []B {
	out := make([]B, 0, len(in))
	for _, x := range in {
		out = append(out, f(x))
	}
	return out
}

func list[T any](v []T, next string) *items[T] {
	out := &items[T]{}
	out.Body.Items, out.Body.Next = v, next
	if out.Body.Items == nil {
		out.Body.Items = []T{}
	}
	return out
}

func single[A, B any](v A, err error, f func(A) B) (*one[B], error) {
	if err != nil {
		return nil, err
	}
	return &one[B]{Body: f(v)}, nil
}

func importResult(ctx context.Context, rep spreadsheet.Report, skipped int, dryRun, partial bool) (*importOutput, error) {
	locale := i18n.LocaleFrom(ctx)
	rows := mapAll(rep.Errors, func(e spreadsheet.RowError) studentImportRowError {
		return studentImportRowError{Row: e.Row, Column: e.Column, Code: string(e.Code), Message: i18n.T(locale, string(e.Code)), Params: e.Params}
	})
	if len(rows) > 0 && !partial {
		return nil, &apperr.Error{Code: spreadsheet.CodeInvalidRows, Status: http.StatusUnprocessableEntity,
			Params: map[string]any{"rowsRead": rep.Rows, "errors": rows}}
	}
	out := &importOutput{Status: http.StatusCreated}
	if dryRun {
		out.Status = http.StatusOK
	}
	out.Body.DryRun, out.Body.RowsRead, out.Body.Created, out.Body.Skipped, out.Body.Errors = dryRun, rep.Rows, len(rep.Created), skipped, rows
	out.Body.Items = mapAll(rep.Created, func(i spreadsheet.Item) studentImportItem {
		return studentImportItem{Row: i.Row, ID: i.ID.String(), Code: i.Code}
	})
	return out, nil
}

func csvTemplate(name string, columns, example []string) *templateOutput {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	_ = w.Write(columns)
	_ = w.Write(example)
	w.Flush()
	return &templateOutput{ContentType: "text/csv; charset=utf-8", ContentDisposition: `attachment; filename="` + name + `"`, Body: buf.Bytes()}
}

// op fills in what every M06 operation shares.
func op(o huma.Operation) huma.Operation {
	o.Metadata = map[string]any{"module": "M06"}
	o.Errors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	if o.Method == http.MethodPost && o.DefaultStatus == 0 {
		o.DefaultStatus = http.StatusOK
	}
	return o
}

const importMaxBody = 2*spreadsheet.MaxBytes + 64<<10

// ---------- operations ----------

// RegisterStudents adds the M06 operations to api (A-13, A-14, S-01 to S-05).
func RegisterStudents(api huma.API, s *student.Service) {
	registerMatriculation(api, s)
	registerRecords(api, s)
	registerDocuments(api, s)
	registerCorrections(api, s)
	registerStatus(api, s)
}

func registerMatriculation(api huma.API, s *student.Service) {
	huma.Register(api, op(huma.Operation{OperationID: "listCandidates", Method: http.MethodGet, Path: "/v1/matriculation/candidates", Tags: []string{tagMatriculation}, Summary: "The ready list"}),
		func(ctx context.Context, in *struct {
			Status      string `query:"status" enum:"ready,matriculated,removed,"`
			ProgrammeID string `query:"programmeId"`
			Q           string `query:"q" maxLength:"100"`
			After       string `query:"after"`
			Limit       int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
		}) (*items[Candidate], error) {
			f := student.CandidateFilter{Status: student.CandidateStatus(in.Status), ProgrammeID: optID(&in.ProgrammeID), Query: in.Q, After: in.After}
			v, next, err := s.ListCandidates(ctx, f, in.Limit)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toCandidate), next), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "addCandidate", Method: http.MethodPost, Path: "/v1/matriculation/candidates", Tags: []string{tagMatriculation}, Summary: "Add someone admitted to the ready list", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *struct{ Body CandidateBody }) (*one[Candidate], error) {
			c, err := in.Body.input()
			if err != nil {
				return nil, err
			}
			v, err := s.AddCandidate(ctx, c)
			return single(v, err, toCandidate)
		})
	huma.Register(api, op(huma.Operation{OperationID: "editCandidate", Method: http.MethodPut, Path: "/v1/matriculation/candidates/{id}", Tags: []string{tagMatriculation}, Summary: "Correct someone on the ready list"}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				CandidateBody
				Version int `json:"version" minimum:"1"`
			}
		}) (*one[Candidate], error) {
			c, err := in.Body.input()
			if err != nil {
				return nil, err
			}
			v, err := s.EditCandidate(ctx, must(in.ID), in.Body.Version, c)
			return single(v, err, toCandidate)
		})
	huma.Register(api, op(huma.Operation{OperationID: "removeCandidate", Method: http.MethodPost, Path: "/v1/matriculation/candidates/{id}/remove", Tags: []string{tagMatriculation}, Summary: "Take someone off the ready list"}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version int    `json:"version" minimum:"1"`
				Reason  string `json:"reason" minLength:"1" maxLength:"500"`
			}
		}) (*one[Candidate], error) {
			v, err := s.RemoveCandidate(ctx, must(in.ID), in.Body.Version, in.Body.Reason)
			return single(v, err, toCandidate)
		})
	huma.Register(api, op(huma.Operation{OperationID: "importCandidates", Method: http.MethodPost, Path: "/v1/matriculation/candidates/import", Tags: []string{tagMatriculation},
		Summary: "Fill the ready list from a spreadsheet: all rows or none", MaxBodyBytes: importMaxBody}),
		func(ctx context.Context, in *importInput) (*importOutput, error) {
			f := in.RawBody.Data().File
			defer func() { _ = f.Close() }()
			rep, err := s.ImportCandidates(ctx, f.Filename, f, in.DryRun)
			if err != nil {
				return nil, err
			}
			return importResult(ctx, rep, 0, in.DryRun, false)
		})
	huma.Register(api, op(huma.Operation{OperationID: "candidatesTemplate", Method: http.MethodGet, Path: "/v1/matriculation/candidates/import/template", Tags: []string{tagMatriculation}, Summary: "The ready list's CSV template"}),
		func(context.Context, *struct{}) (*templateOutput, error) {
			return csvTemplate("ready-list.csv", student.CandidateColumns, []string{"ADM-2026-0001", "Ngwa", "Brenda", "2007-03-14", "brenda@example.com", "CSC-BSC", "100", "national", "2026", "Bamenda", "F", "Cameroonian", "+237670000000"}), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "previewMatriculation", Method: http.MethodPost, Path: "/v1/matriculation/preview", Tags: []string{tagMatriculation}, Summary: "The matricules a batch would issue. Nothing is reserved"}),
		func(ctx context.Context, in *idsInput) (*items[previewItem], error) {
			v, err := s.Preview(ctx, mapAll(in.Body.CandidateIDs, must))
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(p student.PreviewItem) previewItem {
				code, msg := problem(ctx, p.Problem)
				return previewItem{CandidateID: p.CandidateID.String(), Reference: p.Reference, Matricule: p.Matricule, Readmission: p.Readmission, Problem: code, Message: msg}
			}), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "matriculateBatch", Method: http.MethodPost, Path: "/v1/matriculation/batches", Tags: []string{tagMatriculation},
		Summary: "Issue matricules, accounts and records", Description: "Each candidate is handled on their own: a failure doesn't stop the batch, and sending the same ids again finishes the rest without duplicates."}),
		func(ctx context.Context, in *idsInput) (*items[batchItem], error) {
			v, err := s.Matriculate(ctx, mapAll(in.Body.CandidateIDs, must))
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(b student.BatchItem) batchItem {
				code, msg := problem(ctx, b.Err)
				return batchItem{CandidateID: b.CandidateID.String(), Reference: b.Reference, Outcome: b.Outcome, Matricule: b.Matricule, StudentID: idStr(b.StudentID), InviteSent: b.InviteSent, Problem: code, Message: msg}
			}), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "migrateStudents", Method: http.MethodPost, Path: "/v1/students/migrate", Tags: []string{tagMatriculation},
		Summary: "Bring current students over, keeping their matricule", Description: "Nothing is saved while a row fails, unless `skipErrors` is set. No email is sent: use `/v1/students/{id}/invite`.", MaxBodyBytes: importMaxBody}),
		func(ctx context.Context, in *importInput) (*importOutput, error) {
			f := in.RawBody.Data().File
			defer func() { _ = f.Close() }()
			rep, err := s.Migrate(ctx, f.Filename, f, in.DryRun, in.SkipErrors)
			if err != nil {
				return nil, err
			}
			return importResult(ctx, rep.Report, rep.Skipped, in.DryRun, in.SkipErrors)
		})
	huma.Register(api, op(huma.Operation{OperationID: "migrationTemplate", Method: http.MethodGet, Path: "/v1/students/migrate/template", Tags: []string{tagMatriculation}, Summary: "The migration CSV template"}),
		func(context.Context, *struct{}) (*templateOutput, error) {
			return csvTemplate("student-migration.csv", student.MigrationColumns, []string{"UBa24S0001", "Tabi", "Joel", "2005-09-02", "joel@example.com", "CSC-BSC", "200", "national", "2024", "Kumba", "M", "Cameroonian", "+237670000001", "active", "yes"}), nil
		})
}

func registerRecords(api huma.API, s *student.Service) {
	huma.Register(api, op(huma.Operation{OperationID: "listStudents", Method: http.MethodGet, Path: "/v1/students", Tags: []string{tagStudents}, Summary: "Student records in your scope"}),
		func(ctx context.Context, in *struct {
			Status      string `query:"status"`
			FacultyID   string `query:"facultyId"`
			ProgrammeID string `query:"programmeId"`
			Level       int    `query:"level"`
			Q           string `query:"q" maxLength:"100"`
			After       string `query:"after"`
			Limit       int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
		}) (*items[StudentRow], error) {
			f := student.StudentFilter{Status: student.Status(in.Status), FacultyID: optID(&in.FacultyID), ProgrammeID: optID(&in.ProgrammeID), Query: in.Q, After: in.After}
			if in.Level > 0 {
				f.Level = &in.Level
			}
			v, next, err := s.ListStudents(ctx, f, in.Limit)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(l student.Listed) StudentRow {
				return StudentRow{ID: l.ID.String(), Matricule: l.Matricule, FamilyName: l.FamilyName, GivenNames: l.GivenNames, ProgrammeID: l.ProgrammeID.String(),
					FacultyID: l.FacultyID.String(), Level: l.Level, Category: l.Category, Status: string(l.Status), Origin: string(l.Origin)}
			}), next), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "getStudent", Method: http.MethodGet, Path: "/v1/students/{id}", Tags: []string{tagStudents}, Summary: "One student's record"}),
		func(ctx context.Context, in *idInput) (*one[StudentRecord], error) {
			v, err := s.GetProfile(ctx, must(in.ID))
			return single(v, err, toRecord)
		})
	huma.Register(api, op(huma.Operation{OperationID: "inviteStudent", Method: http.MethodPost, Path: "/v1/students/{id}/invite", Tags: []string{tagStudents}, Summary: "Send or resend the activation email", DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *idInput) (*noContent, error) {
			return &noContent{}, s.SendInvite(ctx, must(in.ID))
		})
	huma.Register(api, op(huma.Operation{OperationID: "getStudentFileUrl", Method: http.MethodGet, Path: "/v1/students/{id}/files/{fileId}/url", Tags: []string{tagStudents}, Summary: "A short-lived link to a file on the record"}),
		func(ctx context.Context, in *struct {
			ID     string `path:"id" format:"uuid"`
			FileID string `path:"fileId" format:"uuid"`
		}) (*one[fileURL], error) {
			url, until, err := s.FileURL(ctx, must(in.ID), must(in.FileID))
			if err != nil {
				return nil, err
			}
			return &one[fileURL]{Body: fileURL{URL: url, ExpiresAt: until}}, nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "getMyStudentRecord", Method: http.MethodGet, Path: "/v1/me/student", Tags: []string{tagStudents}, Summary: "My student record (S-02)"}),
		func(ctx context.Context, _ *struct{}) (*one[StudentRecord], error) {
			v, err := s.MyProfile(ctx)
			return single(v, err, toRecord)
		})
	huma.Register(api, op(huma.Operation{OperationID: "updateMyContact", Method: http.MethodPatch, Path: "/v1/me/student/contact", Tags: []string{tagStudents}, Summary: "Update my contact details (S-02)", Description: "A new phone number is saved unverified."}),
		func(ctx context.Context, in *struct {
			Body struct {
				Version        int     `json:"version" minimum:"1"`
				Phone          *string `json:"phone,omitempty" maxLength:"20"`
				Email          *string `json:"email,omitempty" maxLength:"200"`
				Address        *string `json:"address,omitempty" maxLength:"300"`
				EmergencyName  *string `json:"emergencyName,omitempty" maxLength:"150"`
				EmergencyPhone *string `json:"emergencyPhone,omitempty" maxLength:"20"`
			}
		}) (*one[StudentRecord], error) {
			b := in.Body
			if _, err := s.UpdateMyContact(ctx, b.Version, student.ContactChanges{Phone: b.Phone, Email: b.Email, Address: b.Address, EmergencyName: b.EmergencyName, EmergencyPhone: b.EmergencyPhone}); err != nil {
				return nil, err
			}
			v, err := s.MyProfile(ctx)
			return single(v, err, toRecord)
		})
}

func registerDocuments(api huma.API, s *student.Service) {
	huma.Register(api, op(huma.Operation{OperationID: "listRequirements", Method: http.MethodGet, Path: "/v1/document-requirements", Tags: []string{tagDocuments}, Summary: "What students must submit"}),
		func(ctx context.Context, in *struct {
			All bool `query:"all" doc:"Include retired ones"`
		}) (*items[Requirement], error) {
			v, err := s.Requirements(ctx, in.All)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toRequirement), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "createRequirement", Method: http.MethodPost, Path: "/v1/document-requirements", Tags: []string{tagDocuments}, Summary: "Add a required document", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *struct {
			Body struct {
				Code     string `json:"code" minLength:"2" maxLength:"40" example:"birth_certificate"`
				NameEN   string `json:"nameEn" minLength:"1" maxLength:"200"`
				NameFR   string `json:"nameFr" minLength:"1" maxLength:"200"`
				Required bool   `json:"required"`
			}
		}) (*one[Requirement], error) {
			v, err := s.CreateRequirement(ctx, in.Body.Code, in.Body.NameEN, in.Body.NameFR, in.Body.Required)
			return single(v, err, toRequirement)
		})
	huma.Register(api, op(huma.Operation{OperationID: "editRequirement", Method: http.MethodPatch, Path: "/v1/document-requirements/{id}", Tags: []string{tagDocuments}, Summary: "Change or retire a required document"}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version  int     `json:"version" minimum:"1"`
				NameEN   *string `json:"nameEn,omitempty" maxLength:"200"`
				NameFR   *string `json:"nameFr,omitempty" maxLength:"200"`
				Required *bool   `json:"required,omitempty"`
				Active   *bool   `json:"active,omitempty"`
			}
		}) (*one[Requirement], error) {
			b := in.Body
			v, err := s.EditRequirement(ctx, must(in.ID), b.Version, b.NameEN, b.NameFR, b.Required, b.Active)
			return single(v, err, toRequirement)
		})
	huma.Register(api, op(huma.Operation{OperationID: "getMyDocuments", Method: http.MethodGet, Path: "/v1/me/documents", Tags: []string{tagDocuments}, Summary: "My document checklist (S-03)"}),
		func(ctx context.Context, _ *struct{}) (*items[ChecklistItem], error) {
			v, err := s.MyDocuments(ctx)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, func(d student.DocumentState) ChecklistItem {
				it := ChecklistItem{Requirement: toRequirement(d.Requirement)}
				if d.Submission != nil {
					x := toDocument(*d.Submission)
					it.Document = &x
				}
				return it
			}), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "submitMyDocument", Method: http.MethodPut, Path: "/v1/me/documents/{requirementId}", Tags: []string{tagDocuments}, Summary: "Submit or replace a document"}),
		func(ctx context.Context, in *struct {
			RequirementID string `path:"requirementId" format:"uuid"`
			Body          struct {
				FileID string `json:"fileId" format:"uuid" doc:"A confirmed upload of yours"`
			}
		}) (*one[Document], error) {
			v, err := s.SubmitDocument(ctx, must(in.RequirementID), must(in.Body.FileID))
			return single(v, err, toDocument)
		})
	huma.Register(api, op(huma.Operation{OperationID: "documentReviewQueue", Method: http.MethodGet, Path: "/v1/documents/review", Tags: []string{tagDocuments}, Summary: "Documents waiting for your review, oldest first"}),
		func(ctx context.Context, in *struct {
			Limit int `query:"limit" minimum:"1" maximum:"200" default:"50"`
		}) (*items[QueuedDocument], error) {
			v, err := s.ReviewQueue(ctx, in.Limit)
			if err != nil {
				return nil, err
			}
			locale := i18n.LocaleFrom(ctx)
			return list(mapAll(v, func(q student.QueueItem) QueuedDocument {
				name := q.NameEN
				if locale == "fr" {
					name = q.NameFR
				}
				return QueuedDocument{Document: toDocument(q.Submission), Matricule: q.Matricule, Name: q.Name, RequirementCode: q.RequirementCode, RequirementName: name}
			}), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "reviewDocument", Method: http.MethodPost, Path: "/v1/documents/{id}/review", Tags: []string{tagDocuments}, Summary: "Accept or reject a document"}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version int    `json:"version" minimum:"1"`
				Accept  bool   `json:"accept"`
				Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Required when rejecting"`
			}
		}) (*one[Document], error) {
			v, err := s.ReviewDocument(ctx, must(in.ID), in.Body.Version, in.Body.Accept, in.Body.Reason)
			return single(v, err, toDocument)
		})
}

func registerCorrections(api huma.API, s *student.Service) {
	huma.Register(api, op(huma.Operation{OperationID: "listMyCorrections", Method: http.MethodGet, Path: "/v1/me/record-corrections", Tags: []string{tagCorrections}, Summary: "My correction requests"}),
		func(ctx context.Context, _ *struct{}) (*items[Correction], error) {
			v, err := s.MyCorrections(ctx)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toCorrection), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "requestCorrection", Method: http.MethodPost, Path: "/v1/me/record-corrections", Tags: []string{tagCorrections}, Summary: "Ask to change a locked field, with proof (S-04)", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *struct {
			Body struct {
				Field       string `json:"field" enum:"family_name,given_names,date_of_birth,place_of_birth,sex,nationality"`
				NewValue    string `json:"newValue" minLength:"1" maxLength:"200"`
				Reason      string `json:"reason,omitempty" maxLength:"500"`
				ProofFileID string `json:"proofFileId" format:"uuid"`
			}
		}) (*one[Correction], error) {
			b := in.Body
			v, err := s.RequestCorrection(ctx, b.Field, b.NewValue, b.Reason, must(b.ProofFileID))
			return single(v, err, toCorrection)
		})
	huma.Register(api, op(huma.Operation{OperationID: "replyCorrection", Method: http.MethodPost, Path: "/v1/me/record-corrections/{id}/reply", Tags: []string{tagCorrections}, Summary: "Answer a request for more information"}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version     int     `json:"version" minimum:"1"`
				NewValue    string  `json:"newValue,omitempty" maxLength:"200"`
				ProofFileID *string `json:"proofFileId,omitempty" format:"uuid"`
			}
		}) (*one[Correction], error) {
			v, err := s.ReplyCorrection(ctx, must(in.ID), in.Body.Version, in.Body.NewValue, optID(in.Body.ProofFileID))
			return single(v, err, toCorrection)
		})
	huma.Register(api, op(huma.Operation{OperationID: "listCorrections", Method: http.MethodGet, Path: "/v1/record-corrections", Tags: []string{tagCorrections}, Summary: "The registry's correction queue"}),
		func(ctx context.Context, in *struct {
			StudentID string `query:"studentId"`
			Status    string `query:"status"`
			Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
		}) (*items[Correction], error) {
			v, err := s.Corrections(ctx, optID(&in.StudentID), student.CorrectionStatus(in.Status), in.Limit)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toCorrection), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "decideCorrection", Method: http.MethodPost, Path: "/v1/record-corrections/{id}/decide", Tags: []string{tagCorrections}, Summary: "Approve, reject or ask for more (`approve`, `reject`, `ask`)"}),
		func(ctx context.Context, in *decisionInput) (*one[Correction], error) {
			v, err := s.DecideCorrection(ctx, must(in.ID), in.Body.Version, in.Body.Decision, in.Body.Note)
			return single(v, err, toCorrection)
		})
}

func registerStatus(api huma.API, s *student.Service) {
	huma.Register(api, op(huma.Operation{OperationID: "listMyStatusRequests", Method: http.MethodGet, Path: "/v1/me/status-requests", Tags: []string{tagStatus}, Summary: "My status requests"}),
		func(ctx context.Context, _ *struct{}) (*items[StatusRequest], error) {
			v, err := s.MyRequests(ctx)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toRequest), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "requestMyStatusChange", Method: http.MethodPost, Path: "/v1/me/status-requests", Tags: []string{tagStatus}, Summary: "Ask to defer, withdraw or return (S-05)", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *struct{ Body StatusRequestBody }) (*one[StatusRequest], error) {
			r, err := in.Body.input()
			if err != nil {
				return nil, err
			}
			v, err := s.RequestMine(ctx, r)
			return single(v, err, toRequest)
		})
	huma.Register(api, op(huma.Operation{OperationID: "requestStatusChange", Method: http.MethodPost, Path: "/v1/students/{id}/status-requests", Tags: []string{tagStatus}, Summary: "Enter a status change for a student (A-14)", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body StatusRequestBody
		}) (*one[StatusRequest], error) {
			r, err := in.Body.input()
			if err != nil {
				return nil, err
			}
			v, err := s.RequestFor(ctx, must(in.ID), r)
			return single(v, err, toRequest)
		})
	huma.Register(api, op(huma.Operation{OperationID: "listStatusRequests", Method: http.MethodGet, Path: "/v1/status-requests", Tags: []string{tagStatus}, Summary: "Status requests in your scope"}),
		func(ctx context.Context, in *struct {
			StudentID string `query:"studentId"`
			Status    string `query:"status"`
			Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
		}) (*items[StatusRequest], error) {
			v, err := s.Requests(ctx, optID(&in.StudentID), student.RequestStatus(in.Status), in.Limit)
			if err != nil {
				return nil, err
			}
			return list(mapAll(v, toRequest), ""), nil
		})
	huma.Register(api, op(huma.Operation{OperationID: "decideStatusRequest", Method: http.MethodPost, Path: "/v1/status-requests/{id}/decide", Tags: []string{tagStatus}, Summary: "The Vice-Dean's answer (`approve`, `reject`, `return`)"}),
		func(ctx context.Context, in *decisionInput) (*one[StatusRequest], error) {
			v, err := s.DecideRequest(ctx, must(in.ID), in.Body.Version, in.Body.Decision, in.Body.Note)
			return single(v, err, toRequest)
		})
	huma.Register(api, op(huma.Operation{OperationID: "recordStatusRequest", Method: http.MethodPost, Path: "/v1/status-requests/{id}/record", Tags: []string{tagStatus}, Summary: "The registrar's last step: the record changes"}),
		func(ctx context.Context, in *versionInput) (*one[StatusRequest], error) {
			v, err := s.RecordRequest(ctx, must(in.ID), in.Body.Version)
			return single(v, err, toRequest)
		})
	huma.Register(api, op(huma.Operation{OperationID: "resubmitStatusRequest", Method: http.MethodPost, Path: "/v1/status-requests/{id}/resubmit", Tags: []string{tagStatus}, Summary: "Send a returned request back, by whoever made it"}),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body struct {
				Version        int     `json:"version" minimum:"1"`
				Reason         *string `json:"reason,omitempty" maxLength:"500"`
				EffectiveOn    *string `json:"effectiveOn,omitempty" format:"date"`
				UntilOn        *string `json:"untilOn,omitempty" format:"date"`
				EvidenceFileID *string `json:"evidenceFileId,omitempty" format:"uuid"`
			}
		}) (*one[StatusRequest], error) {
			on, err := optDate(in.Body.EffectiveOn)
			if err != nil {
				return nil, err
			}
			until, err := optDate(in.Body.UntilOn)
			if err != nil {
				return nil, err
			}
			v, err := s.ResubmitRequest(ctx, must(in.ID), in.Body.Version, in.Body.Reason, on, until, optID(in.Body.EvidenceFileID))
			return single(v, err, toRequest)
		})
	huma.Register(api, op(huma.Operation{OperationID: "cancelStatusRequest", Method: http.MethodPost, Path: "/v1/status-requests/{id}/cancel", Tags: []string{tagStatus}, Summary: "Take a request back before it's approved"}),
		func(ctx context.Context, in *versionInput) (*one[StatusRequest], error) {
			v, err := s.CancelRequest(ctx, must(in.ID), in.Body.Version)
			return single(v, err, toRequest)
		})
}
