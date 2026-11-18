package institution

import (
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/matricule"
)

// Editing the profile (PRD Wave 0 M01 A, US-M01-01, 02, 04). Two owners, two field groups
// (PRD M01 roles table): the registrar owns how the institution presents itself and its
// matricule format; the system administrator owns the technical settings.
// TODO(M01): logo (needs file uploads, ADR-011) and signatories per document type (US-M01-03).

// Contact is how the institution is reached; shown on documents.
type Contact struct {
	Address string
	Phone   string
	Email   string
	Website string
}

// Changes is a partial edit: nil leaves a field as it is, "" clears an optional one.
type Changes struct {
	// Registrar (institution.profile.manage)
	NameEN, NameFR           *string
	ShortNameEN, ShortNameFR *string
	Acronym                  *string
	Address, Phone           *string
	Email, Website           *string
	BrandColour              *string
	MatriculeFormat          *string
	Motto, Country, Region   *string
	// System administrator (institution.settings.manage)
	Locale   *string
	TimeZone *string
	Currency *string
}

// HasProfileFields is true when the edit touches a registrar field.
func (c Changes) HasProfileFields() bool {
	return c.NameEN != nil || c.NameFR != nil || c.ShortNameEN != nil || c.ShortNameFR != nil || c.Acronym != nil ||
		c.Address != nil || c.Phone != nil || c.Email != nil || c.Website != nil || c.BrandColour != nil ||
		c.MatriculeFormat != nil || c.Motto != nil || c.Country != nil || c.Region != nil
}

// HasSettings is true when the edit touches a system administrator field.
func (c Changes) HasSettings() bool { return c.Locale != nil || c.TimeZone != nil || c.Currency != nil }

// Currencies the platform can charge in. Money is XAF francs only (platform/money).
var Currencies = []string{"XAF"}

// Locales an institution can default to. Both are always available to users.
var Locales = []string{"en", "fr"}

var (
	ErrMatriculeFormatLocked = apperr.Conflict("institution.matricule_format_locked")
	ErrNoChanges             = invalid("body", "at least one field")
	ErrStaleVersion          = apperr.Conflict(apperr.CodeConflict)
)

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func invalidFormat(err error) error {
	p := map[string]any{"rule": "invalid"}
	if e, ok := err.(*matricule.Error); ok {
		p["rule"] = e.Rule
		if e.Token != "" {
			p["token"] = e.Token
		}
	}
	return apperr.Invalid("institution.matricule_format_invalid", p)
}

var (
	acronymPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	phonePattern   = regexp.MustCompile(`^\+?[0-9][0-9 ]{5,19}$`)
	colourPattern  = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
)

// Edit applies c and returns the profile after it, with the names of the fields that
// really changed (empty: nothing to save). The receiver is left as it is.
//
// matriculeLocked: students already hold matricules in the current format. Changing it then
// is refused (BR-FND-007, A-01: the format locks at the first enrolment), so matricules stay
// unique under one sequence scheme. Setting a first format is always allowed.
func (p Profile) Edit(c Changes, matriculeLocked bool, now time.Time) (Profile, []string, error) {
	n := p
	var changed []string
	set := func(name string, dst *string, v string) {
		if *dst != v {
			*dst = v
			changed = append(changed, name)
		}
	}
	text := func(v *string, field string, min, max int, dst *string) error {
		if v == nil {
			return nil
		}
		s := strings.TrimSpace(*v)
		if l := len([]rune(s)); l < min || l > max {
			return invalid(field, lengthRule(min, max))
		}
		set(field, dst, s)
		return nil
	}
	optional := func(v *string, field string, max int, ok func(string) bool, norm func(string) string, rule string, dst *string) error {
		if v == nil {
			return nil
		}
		s := strings.TrimSpace(*v)
		if norm != nil {
			s = norm(s)
		}
		if s != "" && (len([]rune(s)) > max || (ok != nil && !ok(s))) {
			return invalid(field, rule)
		}
		set(field, dst, s)
		return nil
	}

	for _, err := range []error{
		text(c.NameEN, "nameEn", 1, 200, &n.NameEN),
		text(c.NameFR, "nameFr", 1, 200, &n.NameFR),
		text(c.ShortNameEN, "shortNameEn", 0, 50, &n.ShortNameEN),
		text(c.ShortNameFR, "shortNameFr", 0, 50, &n.ShortNameFR),
		optional(c.Acronym, "acronym", 10, acronymPattern.MatchString, strings.ToUpper, "2 to 10 letters or digits, starting with a letter", &n.Acronym),
		text(c.Address, "address", 0, 500, &n.Contact.Address),
		optional(c.Phone, "phone", 20, phonePattern.MatchString, nil, "digits and spaces, optionally starting with +", &n.Contact.Phone),
		optional(c.Email, "email", 254, validEmail, nil, "an email address", &n.Contact.Email),
		optional(c.Website, "website", 200, validWebsite, nil, "an http or https address", &n.Contact.Website),
		text(c.Motto, "motto", 0, 200, &n.Motto),
		optional(c.Country, "country", 2, countryPattern.MatchString, strings.ToUpper, "a two-letter country code, e.g. CM", &n.Country),
		text(c.Region, "region", 0, 100, &n.Region),
		optional(c.BrandColour, "brandColour", 7, colourPattern.MatchString, strings.ToLower, "#rrggbb", &n.BrandColour),
		oneOf(c.Locale, "defaultLocale", Locales, set, &n.Locale),
		oneOf(c.Currency, "currency", Currencies, set, &n.Currency),
	} {
		if err != nil {
			return Profile{}, nil, err
		}
	}
	if c.TimeZone != nil {
		tz := strings.TrimSpace(*c.TimeZone)
		if !validTimeZone(tz) {
			return Profile{}, nil, invalid("timeZone", "an IANA time zone, e.g. Africa/Douala")
		}
		set("timeZone", &n.TimeZone, tz)
	}
	if c.MatriculeFormat != nil {
		f, err := matricule.Parse(*c.MatriculeFormat)
		if err != nil {
			return Profile{}, nil, invalidFormat(err)
		}
		if f.String() != p.MatriculeFormat && p.MatriculeFormat != "" && matriculeLocked {
			return Profile{}, nil, ErrMatriculeFormatLocked
		}
		set("matriculeFormat", &n.MatriculeFormat, f.String())
	}

	if len(changed) > 0 {
		n.Version, n.UpdatedAt = p.Version+1, &now
	}
	return n, changed, nil
}

// TenantFieldsChanged is true when a field kept on tenants changed (names, language, time
// zone): those go through update_current_tenant and the tenant cache.
func TenantFieldsChanged(changed []string) bool {
	for _, c := range changed {
		switch c {
		case "nameEn", "nameFr", "defaultLocale", "timeZone":
			return true
		}
	}
	return false
}

func oneOf(v *string, field string, allowed []string, set func(string, *string, string), dst *string) error {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	for _, a := range allowed {
		if s == a {
			set(field, dst, s)
			return nil
		}
	}
	return invalid(field, "one of "+strings.Join(allowed, ", "))
}

func lengthRule(min, max int) string {
	if min == 0 {
		return fmt.Sprintf("at most %d characters", max)
	}
	return fmt.Sprintf("%d to %d characters", min, max)
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == ""
}

func validWebsite(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

func validTimeZone(s string) bool {
	if s == "" || s == "Local" {
		return false
	}
	_, err := time.LoadLocation(s)
	return err == nil
}

// ---------- matricule preview (US-M01-02) ----------

// SampleMatricules are what a format gives for a few students entering in year: the first,
// the second and the 412th of a faculty. The format is checked as when it is saved.
func SampleMatricules(format string, year int, facultyCode, programmeCode string) (string, []string, error) {
	f, err := matricule.Parse(format)
	if err != nil {
		return "", nil, invalidFormat(err)
	}
	out := []string{}
	for _, seq := range []int64{1, 2, 412} {
		m, err := f.Build(matricule.Values{Year: year, Faculty: facultyCode, Programme: programmeCode, Seq: seq})
		if err != nil { // 412 doesn't fit a 3-digit sequence: show what fits
			continue
		}
		out = append(out, m)
	}
	return f.String(), out, nil
}
