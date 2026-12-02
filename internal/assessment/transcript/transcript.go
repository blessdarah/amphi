// Package transcript is M16 Transcripts & certificates, A-21 first slice: the Registrar's
// requests for transcripts and attestations, issuing them once no hold blocks the student
// (BR-FIN-002), and official documents with a verification code anyone can check; a reissue
// revokes the one it replaces (BR-LIFE-006).
package transcript

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Kind of document.
type Kind string

const (
	KindTranscript  Kind = "transcript"  // every published semester, with grades and GPAs
	KindAttestation Kind = "attestation" // attests the student's enrolment: programme and level
)

var Kinds = []Kind{KindTranscript, KindAttestation}

func (k Kind) Valid() bool { return k == KindTranscript || k == KindAttestation }

// prefix is a request reference's: TR-2027-000418, AT-2027-000211.
func (k Kind) prefix() string {
	if k == KindAttestation {
		return "AT"
	}
	return "TR"
}

// Status of a request.
type Status string

const (
	StatusRequested Status = "requested" // waiting to be issued (or held)
	StatusIssued    Status = "issued"
	StatusCancelled Status = "cancelled"
)

// DocStatus of an issued document.
type DocStatus string

const (
	DocValid      DocStatus = "valid"
	DocSuperseded DocStatus = "superseded" // a grade on it changed since it was issued: due a free reissue (A-21)
	DocRevoked    DocStatus = "revoked"    // reissued, or withdrawn
)

const (
	MaxCopies = 10
	MaxNote   = 500
	MaxReason = 500
)

// Request is a student's request for a document, recorded by the Registrar.
type Request struct {
	ID, StudentID uuid.UUID
	Kind          Kind
	Copies        int
	Language      string // en, fr
	Reference     string
	Status        Status
	Note          string
	RequestedBy   uuid.UUID
	RequestedAt   time.Time
	DecidedBy     *uuid.UUID
	DecidedAt     *time.Time
	CancelReason  string
	DocumentID    *uuid.UUID
	ReissueDue    bool // a grade on its document changed: the Registry reissues it free (A-21)
	Version       int
}

// Document is an official document as issued: what it says is frozen.
type Document struct {
	ID, StudentID, RequestID uuid.UUID
	Kind                     Kind
	Code                     string
	Status                   DocStatus
	Content                  Content
	IssuedBy                 uuid.UUID
	IssuedAt                 time.Time
	RevokedAt                *time.Time
	RevokedBy, ReplacedBy    *uuid.UUID
	RevokeReason             string
	SupersededAt             *time.Time
}

// Content is what a document says.
type Content struct {
	Name          string     `json:"name"`
	Matricule     string     `json:"matricule"`
	ProgrammeCode string     `json:"programmeCode"`
	ProgrammeEN   string     `json:"programmeEn"`
	ProgrammeFR   string     `json:"programmeFr"`
	Level         int        `json:"level"`
	Status        string     `json:"status"` // the student's status when issued: active, graduated …
	Language      string     `json:"language"`
	Semesters     []Semester `json:"semesters,omitempty"` // transcripts only
	Attempted     int        `json:"attempted,omitempty"`
	Earned        int        `json:"earned,omitempty"`
	CGPA          *float64   `json:"cgpa,omitempty"`
}

// Semester is one published semester on a transcript.
type Semester struct {
	SemesterID uuid.UUID `json:"semesterId"`
	NameEN     string    `json:"nameEn"`
	NameFR     string    `json:"nameFr"`
	Year       string    `json:"year"`
	Level      int       `json:"level"`
	Attempted  int       `json:"attempted"`
	Earned     int       `json:"earned"`
	GPA        *float64  `json:"gpa,omitempty"`
	Outcome    string    `json:"outcome"`
	Courses    []Course  `json:"courses"`
}

// Course is one course line on a transcript.
type Course struct {
	Code    string   `json:"code"`
	TitleEN string   `json:"titleEn"`
	TitleFR string   `json:"titleFr"`
	Credits int      `json:"credits"`
	Total   *int     `json:"total,omitempty"` // tenths
	Letter  string   `json:"letter,omitempty"`
	Point   *float64 `json:"point,omitempty"`
	Outcome string   `json:"outcome"` // passed, compensated, failed, deferred
}

var (
	ErrNotFound       = apperr.NotFound("transcripts.not_found")
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
	ErrHeld           = apperr.Conflict("transcripts.held")       // a hold blocks transcripts (BR-FIN-002)
	ErrNoResults      = apperr.Conflict("transcripts.no_results") // no published results to put on a transcript
	ErrRevoked        = apperr.Conflict("transcripts.revoked")    // only a valid document is reissued
	ErrUnknownStudent = apperr.NotFound("transcripts.unknown_student")
)

// ErrorCodes are this package's error codes (the i18n catalogue has a message for each).
var ErrorCodes = []string{"transcripts.not_found", "transcripts.held", "transcripts.no_results", "transcripts.revoked",
	"transcripts.unknown_student", "transcripts.wrong_status"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have Status, need Status) error {
	return &apperr.Error{Code: "transcripts.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": []Status{need}}}
}

// NewRequest checks a request before it is recorded.
func NewRequest(kind Kind, copies int, language, note string) (Request, error) {
	note = strings.TrimSpace(note)
	switch {
	case !kind.Valid():
		return Request{}, invalid("kind", "enum")
	case copies < 1 || copies > MaxCopies:
		return Request{}, invalid("copies", "range")
	case language != "en" && language != "fr":
		return Request{}, invalid("language", "enum")
	case len([]rune(note)) > MaxNote:
		return Request{}, invalid("note", "max")
	}
	return Request{Kind: kind, Copies: copies, Language: language, Note: note, Status: StatusRequested, Version: 1}, nil
}

// Reference makes a request's reference: TR-2027-000418.
func Reference(k Kind, year, n int) string { return fmt.Sprintf("%s-%d-%06d", k.prefix(), year, n) }

// Issue marks a request issued as a document.
func (r *Request) Issue(doc uuid.UUID, by uuid.UUID, now time.Time) error {
	if r.Status != StatusRequested {
		return wrongStatus(r.Status, StatusRequested)
	}
	r.Status, r.DocumentID, r.DecidedBy, r.DecidedAt = StatusIssued, &doc, &by, &now
	r.Version++
	return nil
}

// Cancel withdraws a request with a reason.
func (r *Request) Cancel(reason string, by uuid.UUID, now time.Time) error {
	if r.Status != StatusRequested {
		return wrongStatus(r.Status, StatusRequested)
	}
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return invalid("reason", "required")
	case len([]rune(reason)) > MaxReason:
		return invalid("reason", "max")
	}
	r.Status, r.CancelReason, r.DecidedBy, r.DecidedAt = StatusCancelled, reason, &by, &now
	r.Version++
	return nil
}

// Revoke withdraws a valid document; replacedBy is the reissue that replaces it, if any.
func (d *Document) Revoke(by uuid.UUID, reason string, replacedBy *uuid.UUID, now time.Time) error {
	if d.Status != DocValid && d.Status != DocSuperseded {
		return ErrRevoked
	}
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return invalid("reason", "required")
	case len([]rune(reason)) > MaxReason:
		return invalid("reason", "max")
	}
	d.Status, d.RevokedAt, d.RevokedBy, d.RevokeReason, d.ReplacedBy = DocRevoked, &now, &by, reason, replacedBy
	return nil
}

// codeAlphabet: Crockford base32, no I, L, O or U (nothing to misread on paper).
const codeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewCode makes a verification code: three groups of four, like 7K3Q-92PD-X4MT (60 bits).
func NewCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var sb strings.Builder
	for i, x := range b {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(codeAlphabet[int(x)%len(codeAlphabet)])
	}
	return sb.String(), nil
}

// NormalCode reads a code as typed: upper case, O as 0, I and L as 1, dashes where they belong.
func NormalCode(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1").Replace(s))
	if len(s) != 12 {
		return s
	}
	return s[0:4] + "-" + s[4:8] + "-" + s[8:12]
}

// CGPA is the credit-weighted mean of the graded courses, each course counted once: its best
// attempt (best is true) or its latest.
func CGPA(semesters []Semester, best bool, round func(float64) float64) *float64 {
	type attempt struct {
		point   float64
		credits int
	}
	by := map[string]attempt{}
	var order []string
	for _, s := range semesters {
		for _, c := range s.Courses {
			if c.Point == nil {
				continue
			}
			a, seen := by[c.Code]
			if !seen {
				order = append(order, c.Code)
			}
			if !seen || !best || *c.Point > a.point {
				by[c.Code] = attempt{point: *c.Point, credits: c.Credits}
			}
		}
	}
	var sum float64
	var credits int
	for _, code := range order {
		a := by[code]
		sum += a.point * float64(a.credits)
		credits += a.credits
	}
	if credits == 0 {
		return nil
	}
	g := round(sum / float64(credits))
	return &g
}

// Supersede marks a valid transcript out of date: a grade on it changed after it was issued
// (A-21). Its code says so when checked; its request is due a free reissue.
func (d *Document) Supersede(now time.Time) bool {
	if d.Status != DocValid {
		return false
	}
	d.Status, d.SupersededAt = DocSuperseded, &now
	return true
}

// Covers: the document's content includes the semester.
func (d Document) Covers(semester uuid.UUID) bool {
	for _, s := range d.Content.Semesters {
		if s.SemesterID == semester {
			return true
		}
	}
	return false
}

// Shows: the document's line for the course in the semester already has this mark (tenths).
func (d Document) Shows(semester uuid.UUID, course string, total int) bool {
	for _, s := range d.Content.Semesters {
		if s.SemesterID != semester {
			continue
		}
		for _, c := range s.Courses {
			if c.Code == course && c.Total != nil && *c.Total == total {
				return true
			}
		}
	}
	return false
}
