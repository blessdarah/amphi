// Package notification is M28 communications, Wave 1 minimum (Student Flows S-26, ADR-013):
// personal notifications made from domain events, announcements to an audience, and one inbox
// for both. Pure rules live in this file, announcement.go and policy.go.
package notification

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Notification is one personal message to one person, from one event, on one channel. Its text
// is rendered when read, in the reader's language, from its kind's template and its parameters.
type Notification struct {
	ID        uuid.UUID
	PersonID  uuid.UUID
	EventID   uuid.UUID
	Kind      string
	Params    map[string]string
	Link      Link
	Critical  bool
	CreatedAt time.Time
	ReadAt    *time.Time
}

// Link is the screen where the student acts on it, and what that screen needs.
type Link struct {
	Screen string            `json:"screen"`
	Params map[string]string `json:"params,omitempty"`
}

// Screens a notification can open (the clients map each to a route).
const (
	ScreenProfile       = "profile"
	ScreenDocuments     = "documents"
	ScreenFees          = "fees"
	ScreenReceipt       = "receipt"
	ScreenPayment       = "payment"
	ScreenBankSlip      = "bank_slip"
	ScreenRegistration  = "registration"
	ScreenAnnouncement  = "announcement"
	ScreenApplication   = "application"    // an applicant's application (M05): params applicationId
	ScreenAdmissionList = "admission_list" // a faculty's admission list (M05): params intakeId, facultyId
	ScreenResults       = "results"        // a student's published results (M15): params semesterId
)

var Screens = []string{ScreenProfile, ScreenDocuments, ScreenFees, ScreenReceipt, ScreenPayment, ScreenBankSlip,
	ScreenRegistration, ScreenAnnouncement, ScreenApplication, ScreenAdmissionList, ScreenResults}

var placeholder = regexp.MustCompile(`\{([a-z]+)\}`)

// Render fills a template's {placeholders} from params. A placeholder with no value is left
// empty, never shown as "{name}".
func Render(template string, params map[string]string) string {
	return strings.TrimSpace(placeholder.ReplaceAllStringFunc(template, func(m string) string {
		return params[m[1:len(m)-1]]
	}))
}

// Placeholders lists the names a template uses.
func Placeholders(template string) []string {
	var out []string
	for _, m := range placeholder.FindAllStringSubmatch(template, -1) {
		out = append(out, m[1])
	}
	return out
}

// Unsafe names placeholders a notification may never carry: marks, balances, amounts, health
// (BR-ACCESS-007). Templates and rules are checked against it at start-up.
var Unsafe = []string{"amount", "balance", "mark", "marks", "grade", "gpa", "score", "health", "diagnosis", "reason"}
