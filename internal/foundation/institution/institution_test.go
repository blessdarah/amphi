package institution

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

func asAppErr(t *testing.T, err error) *apperr.Error {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) {
		t.Fatalf("want an apperr, got %v", err)
	}
	return e
}

func TestGoLive(t *testing.T) {
	onboarding := Profile{ID: uuid.New(), Slug: "newu", Status: StatusOnboarding}
	allOK := []Check{{CheckActiveFaculty, true}, {CheckActiveDepartment, true}}

	p, err := onboarding.GoLive(allOK)
	if err != nil || p.Status != StatusActive || p.ID != onboarding.ID {
		t.Fatalf("ready school: %+v %v", p, err)
	}
	if onboarding.Status != StatusOnboarding {
		t.Fatal("GoLive must not change the receiver")
	}

	_, err = onboarding.GoLive([]Check{{CheckActiveFaculty, true}, {CheckActiveDepartment, false}})
	e := asAppErr(t, err)
	if e.Code != "institution.not_ready" || e.Status != 409 ||
		!reflect.DeepEqual(e.Params["failed"], []string{CheckActiveDepartment}) {
		t.Fatalf("not ready: %+v", e)
	}

	_, err = onboarding.GoLive([]Check{{CheckActiveFaculty, false}, {CheckActiveDepartment, false}})
	if f := asAppErr(t, err).Params["failed"]; !reflect.DeepEqual(f, []string{CheckActiveFaculty, CheckActiveDepartment}) {
		t.Fatalf("failed checks keep their order: %v", f)
	}

	for _, st := range []Status{StatusActive, StatusSuspended, StatusOffboarded} {
		p := onboarding
		p.Status = st
		// Status is checked first: a live school is never told it is "not ready".
		_, err := p.GoLive([]Check{{CheckActiveFaculty, false}})
		if e := asAppErr(t, err); e.Code != "institution.not_onboarding" || e.Status != 409 {
			t.Fatalf("%s: %+v", st, e)
		}
	}
}

func TestReady(t *testing.T) {
	if !Ready(nil) || !Ready([]Check{{"a", true}}) || Ready([]Check{{"a", true}, {"b", false}}) {
		t.Fatal("Ready")
	}
}

func TestErrorCodesListed(t *testing.T) {
	codes := map[string]bool{}
	for _, c := range ErrorCodes {
		codes[c] = true
	}
	for _, err := range []error{ErrNotOnboarding, notReady(nil), ErrMatriculeFormatLocked, invalidFormat(nil)} {
		if c := string(asAppErr(t, err).Code); !codes[c] {
			t.Fatalf("%s missing from ErrorCodes", c)
		}
	}
}

func TestName(t *testing.T) {
	p := Profile{NameEN: "New University", NameFR: "Nouvelle Université"}
	if p.Name("fr") != "Nouvelle Université" || p.Name("en") != "New University" {
		t.Fatal("Name")
	}
}

func str(s string) *string { return &s }

func TestEdit(t *testing.T) {
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	p := Profile{ID: uuid.New(), NameEN: "University of Bamenda", NameFR: "Université de Bamenda",
		Locale: "en", TimeZone: "Africa/Douala", Currency: "XAF"}

	n, changed, err := p.Edit(Changes{
		NameEN: str("  The University of Bamenda "), ShortNameEN: str("UBa"), Acronym: str("uba"),
		Email: str("registrar@uniba.cm"), Website: str("https://uniba.cm"), Phone: str("+237 222 00 00 00"),
		BrandColour: str("#1F4E79"), MatriculeFormat: str("{yy}{fac}{seq:4}"), Locale: str("fr"),
		TimeZone: str("Africa/Lagos"), NameFR: str("Université de Bamenda"), // unchanged: not listed
	}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"nameEn", "shortNameEn", "acronym", "phone", "email", "website", "brandColour",
		"defaultLocale", "timeZone", "matriculeFormat"}
	if !reflect.DeepEqual(changed, want) {
		t.Fatalf("changed %v", changed)
	}
	if n.NameEN != "The University of Bamenda" || n.Acronym != "UBA" || n.BrandColour != "#1f4e79" ||
		n.MatriculeFormat != "{YY}{FAC}{SEQ:4}" || n.Version != 1 || n.UpdatedAt == nil || !n.UpdatedAt.Equal(now) {
		t.Fatalf("edited: %+v", n)
	}
	if p.Version != 0 || p.NameEN != "University of Bamenda" {
		t.Fatal("Edit must not change the receiver")
	}
	if !TenantFieldsChanged(changed) || TenantFieldsChanged([]string{"email", "matriculeFormat"}) {
		t.Fatal("TenantFieldsChanged")
	}

	// Nothing really changes: no new version.
	same, changed, err := n.Edit(Changes{Acronym: str("UBA"), Email: str(" registrar@uniba.cm ")}, false, now)
	if err != nil || len(changed) != 0 || same.Version != 1 {
		t.Fatalf("no-op: %v %v %d", changed, err, same.Version)
	}

	// "" clears an optional field.
	cleared, changed, err := n.Edit(Changes{Website: str(""), BrandColour: str("")}, false, now)
	if err != nil || cleared.Contact.Website != "" || cleared.BrandColour != "" || len(changed) != 2 {
		t.Fatalf("clear: %+v %v %v", cleared, changed, err)
	}
}

func TestEditRefuses(t *testing.T) {
	p := Profile{NameEN: "A", NameFR: "B", Locale: "en", TimeZone: "Africa/Douala", Currency: "XAF"}
	cases := map[string]Changes{
		"nameEn":        {NameEN: str("  ")},
		"nameFr":        {NameFR: str(strings.Repeat("x", 201))},
		"shortNameEn":   {ShortNameEN: str(strings.Repeat("x", 51))},
		"acronym":       {Acronym: str("1UB")},
		"phone":         {Phone: str("call me")},
		"email":         {Email: str("Registrar <r@uniba.cm>")},
		"website":       {Website: str("ftp://uniba.cm")},
		"brandColour":   {BrandColour: str("blue")},
		"defaultLocale": {Locale: str("de")},
		"timeZone":      {TimeZone: str("Mars/Olympus")},
		"currency":      {Currency: str("EUR")},
	}
	for field, c := range cases {
		_, _, err := p.Edit(c, false, time.Now())
		if e := asAppErr(t, err); e.Code != "request.invalid" || e.Params["field"] != field {
			t.Errorf("%s: %+v", field, e)
		}
	}
	for _, tz := range []string{"", "Local"} {
		if _, _, err := p.Edit(Changes{TimeZone: str(tz)}, false, time.Now()); asAppErr(t, err).Params["field"] != "timeZone" {
			t.Errorf("time zone %q accepted", tz)
		}
	}

	_, _, err := p.Edit(Changes{MatriculeFormat: str("{YY}{SEQ:4}")}, false, time.Now())
	if e := asAppErr(t, err); e.Code != "institution.matricule_format_invalid" || e.Status != 422 || e.Params["rule"] != "faculty_missing" {
		t.Fatalf("bad format: %+v", e)
	}
	_, _, err = p.Edit(Changes{MatriculeFormat: str("{YY}{FAC}{SEQ:4}{X}")}, false, time.Now())
	if e := asAppErr(t, err); e.Params["rule"] != "unknown_token" || e.Params["token"] != "{X}" {
		t.Fatalf("token: %+v", e)
	}
}

func TestMatriculeFormatLock(t *testing.T) {
	now := time.Now()
	unset := Profile{NameEN: "A", NameFR: "B"}
	// A first format can always be set, even with students (migrated records).
	if _, _, err := unset.Edit(Changes{MatriculeFormat: str("{YY}{FAC}{SEQ:4}")}, true, now); err != nil {
		t.Fatalf("first format: %v", err)
	}
	set := unset
	set.MatriculeFormat = "{YY}{FAC}{SEQ:4}"
	// Locked: a different format is refused, the same one (any spelling) is a no-op.
	_, _, err := set.Edit(Changes{MatriculeFormat: str("{YYYY}{FAC}{SEQ:5}")}, true, now)
	if e := asAppErr(t, err); e.Code != "institution.matricule_format_locked" || e.Status != 409 {
		t.Fatalf("locked: %+v", e)
	}
	if _, changed, err := set.Edit(Changes{MatriculeFormat: str("{yy}{fac}{seq:4}")}, true, now); err != nil || len(changed) != 0 {
		t.Fatalf("same format: %v %v", changed, err)
	}
	// Not locked yet: it can change.
	if n, _, err := set.Edit(Changes{MatriculeFormat: str("{YYYY}{FAC}{SEQ:5}")}, false, now); err != nil || n.MatriculeFormat != "{YYYY}{FAC}{SEQ:5}" {
		t.Fatalf("unlocked change: %v", err)
	}
}

func TestSampleMatricules(t *testing.T) {
	f, s, err := SampleMatricules(" {yy}{fac}{seq:4}", 2026, "SC", "BSC-CSC")
	if err != nil || f != "{YY}{FAC}{SEQ:4}" || !reflect.DeepEqual(s, []string{"26SC0001", "26SC0002", "26SC0412"}) {
		t.Fatalf("%q %v %v", f, s, err)
	}
	if _, s, _ := SampleMatricules("{YYYY}-{FAC}-{PROG}-{SEQ:3}", 2026, "SC", "BSC-CSC"); !reflect.DeepEqual(s,
		[]string{"2026-SC-BSC-CSC-001", "2026-SC-BSC-CSC-002", "2026-SC-BSC-CSC-412"}) {
		t.Fatalf("prog: %v", s)
	}
	if _, _, err := SampleMatricules("{FAC}{SEQ:4}", 2026, "SC", ""); asAppErr(t, err).Code != "institution.matricule_format_invalid" {
		t.Fatalf("invalid: %v", err)
	}
}

func TestChangeGroups(t *testing.T) {
	if !(Changes{Email: str("")}).HasProfileFields() || (Changes{Email: str("")}).HasSettings() {
		t.Fatal("profile group")
	}
	if (Changes{TimeZone: str("UTC")}).HasProfileFields() || !(Changes{Currency: str("XAF")}).HasSettings() {
		t.Fatal("settings group")
	}
}
