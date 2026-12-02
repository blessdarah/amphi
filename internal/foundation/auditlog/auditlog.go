// Package auditlog is Setup → Audit log (A-24, Paper P6-24): the whole audit log, read-only,
// for the system administrator and the Registrar (audit.read), and its export (audit.export),
// which needs a reason and is itself logged. Modules write the log through audit.Record; this
// only reads it. Nobody can change or delete an entry: the app's database role has no update or
// delete on audit_log.
package auditlog

import (
	"encoding/json"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/audit"
)

// AuditExport is the entry an export writes.
const AuditExport audit.Action = "audit.export"

// Entry is one line of the log with the names the page shows.
type Entry struct {
	ID         uuid.UUID
	At         time.Time
	Action     audit.Action
	EntityType string
	EntityID   uuid.UUID
	ActorKind  string // user, system or job
	ActorID    *uuid.UUID
	ActorName  string   // "" when not a user or no person record
	ActorRoles []string // role keys the actor holds now (the log doesn't keep the role used)
	Subject    string   // the person the record names (its UserID or userId field), if any
	Reason     string
	IP         string // "" for entries from before the IP was kept, and jobs
	UserAgent  string
	Before     json.RawMessage
	After      json.RawMessage
}

// Module is the area of the product an action belongs to, from its first segment.
func (e Entry) Module() string { return ModuleOf(e.Action) }

// Sensitive is whether the action is one of the Sensitive tab's.
func (e Entry) Sensitive() bool { return IsSensitive(e.Action) }

// Verb is the action's last segment: approve, create, revoke.
func (e Entry) Verb() string { return VerbOf(e.Action) }

// Modules, in the order the filter shows them.
var Modules = []string{"setup", "academics", "students", "money", "results", "communications", "other"}

// moduleOf maps an action's first segment to a module.
var moduleOf = map[string]string{
	"institution": "setup", "campus": "setup", "module": "setup", "setup": "setup", "role": "setup", "staff": "setup",
	"user": "setup", "audit": "setup",
	"orgunit": "academics", "programme": "academics", "curriculum": "academics", "course": "academics",
	"calendar": "academics", "rules": "academics", "academic_rules": "academics", "offering": "academics",
	"admission": "students", "student": "students", "registration": "students", "adddrop": "students",
	"document": "students", "hold": "students", "student_credit": "students",
	"fee": "money", "fee_structure": "money", "invoice": "money", "payment": "money", "bankslip": "money",
	"receipt": "money", "statement": "money", "waiver": "money", "scholarship_scheme": "money",
	"scholarship_award": "money",
	"marks":             "results", "results": "results", "appeals": "results", "transcripts": "results",
	"announcement": "communications", "notification": "communications",
}

// ModuleOf is the module of an action ("other" when unknown).
func ModuleOf(a audit.Action) string {
	first, _, _ := strings.Cut(string(a), ".")
	if m, ok := moduleOf[first]; ok {
		return m
	}
	return "other"
}

// prefixes are the first segments of a module's actions.
func prefixes(module string) []string {
	var out []string
	for p, m := range moduleOf {
		if m == module {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// sensitive are the first segments (or whole actions) whose entries are Sensitive: who may
// do what, grades and results, money given or taken, and exports of the log itself.
var sensitive = []string{"role.", "staff.", "audit.", "results.", "appeals.", "transcripts.", "marks.sheet.approve",
	"waiver.", "scholarship_award.", "payment.", "bankslip.", "invoice.", "student.status", "student.correction"}

// IsSensitive reports whether an action is shown on the Sensitive tab.
func IsSensitive(a audit.Action) bool {
	for _, p := range sensitive {
		if strings.HasPrefix(string(a), p) || string(a)+"." == p {
			return true
		}
	}
	return false
}

// VerbOf is the action's last segment.
func VerbOf(a audit.Action) string {
	s := string(a)
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// Field is one top-level field that changed between before and after.
type Field struct {
	Name          string
	Before, After string // "" when absent
}

// Changes are the top-level fields whose value differs, in name order. Nested values are
// shown as JSON. Bookkeeping fields (Version, timestamps of the row itself) are left out.
func (e Entry) Changes() []Field {
	b, a := fields(e.Before), fields(e.After)
	names := map[string]bool{}
	for k := range b {
		names[k] = true
	}
	for k := range a {
		names[k] = true
	}
	var out []Field
	for k := range names {
		if skip[k] {
			continue
		}
		bv, av := b[k], a[k]
		if bv == av {
			continue
		}
		out = append(out, Field{Name: k, Before: bv, After: av})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var skip = map[string]bool{"Version": true, "UpdatedAt": true, "CreatedAt": true, "TenantID": true}

func fields(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 || string(raw) == "null" {
		return out
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return out
	}
	for k, v := range m {
		out[k] = show(v)
	}
	return out
}

// show is a JSON value as text: strings bare, null empty, the rest as JSON.
func show(v json.RawMessage) string {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	if string(v) == "null" {
		return ""
	}
	return string(v)
}

// codeFields name what a record is called, in the order tried. Keys are matched ignoring case:
// most records are written with Go's field names (Matricule), some AuditView methods write
// camelCase JSON (matricule, titleEn).
var codeFields = []string{"Reference", "Matricule", "Number", "StaffNumber", "Code", "CourseCode", "Key", "Role"}

// nameFields describe the record under its code.
var nameFields = []string{"NameEN", "Name", "TitleEN", "Title"}

// snapshot is a record's top-level fields, after over before, keyed in lower case.
func (e Entry) snapshot() map[string]string {
	out := map[string]string{}
	for _, raw := range []json.RawMessage{e.Before, e.After} {
		for k, v := range fields(raw) {
			if v != "" || out[strings.ToLower(k)] == "" {
				out[strings.ToLower(k)] = v
			}
		}
	}
	return out
}

// Field is a top-level field of the record as saved (after, else before), its name matched
// ignoring case; "" when absent. Unlike Changes it includes fields that didn't change (the UserID
// of a role whose end date moved).
func (e Entry) Field(name string) string { return e.snapshot()[strings.ToLower(name)] }

// Record is how the page names an entry's record: a code ("HU24-CSC-0412") and a line under it
// (the person it names, or its name).
func (e Entry) Record() (code, sub string) {
	f := e.snapshot()
	for _, k := range codeFields {
		if v := f[strings.ToLower(k)]; v != "" && len(v) <= 60 && !strings.HasPrefix(v, "{") && !digitsOnly(v) {
			code = v
			break
		}
	}
	sub = e.Subject
	if sub == "" {
		if g, fam := f["givennames"], f["familyname"]; fam != "" {
			sub = strings.TrimSpace(g + " " + fam)
		}
	}
	if sub == "" {
		for _, k := range nameFields {
			if v := f[strings.ToLower(k)]; v != "" && len(v) <= 80 {
				sub = v
				break
			}
		}
	}
	return code, sub
}

func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Device is the browser and system from the User-Agent: "Chrome · Windows" ("" when unknown).
func (e Entry) Device() string { return Device(e.UserAgent) }

// Device reads a User-Agent roughly; it is a hint, not proof.
func Device(ua string) string {
	if ua == "" {
		return ""
	}
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	case strings.HasPrefix(ua, "curl/"):
		browser = "curl"
	}
	system := ""
	switch {
	case strings.Contains(ua, "Android"):
		system = "Android"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		system = "iOS"
	case strings.Contains(ua, "Windows"):
		system = "Windows"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		system = "macOS"
	case strings.Contains(ua, "Linux"):
		system = "Linux"
	}
	switch {
	case browser != "" && system != "":
		return browser + " · " + system
	case browser != "":
		return browser
	default:
		return system
	}
}

// ValidIP reports whether s is an IP address (the search box matches IPs exactly).
func ValidIP(s string) bool { return net.ParseIP(s) != nil }
