package campus

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}

func ptr(s string) *string { return &s }

func TestNewCampus(t *testing.T) {
	c, err := New(uuid.New(), " bambili ", Input{NameEN: "Bambili", NameFR: "Bambili", Town: "Bambili"}, "Africa/Douala", time.Now())
	if err != nil || c.Code != "BAMBILI" || c.TimeZone != "Africa/Douala" || c.Status != StatusActive || c.Version != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	for name, in := range map[string]struct {
		code string
		in   Input
		want string
	}{
		"short code":   {"B", Input{NameEN: "a", NameFR: "a", Town: "t"}, "campus.invalid_code"},
		"digit first":  {"1AB", Input{NameEN: "a", NameFR: "a", Town: "t"}, "campus.invalid_code"},
		"no town":      {"AB", Input{NameEN: "a", NameFR: "a"}, apperrBad},
		"bad tz":       {"AB", Input{NameEN: "a", NameFR: "a", Town: "t", TimeZone: "Mars/Olympus"}, "campus.invalid_time_zone"},
		"local tz":     {"AB", Input{NameEN: "a", NameFR: "a", Town: "t", TimeZone: "Local"}, "campus.invalid_time_zone"},
		"own tz is ok": {"AB", Input{NameEN: "a", NameFR: "a", Town: "t", TimeZone: "Africa/Lagos"}, ""},
	} {
		if _, err := New(uuid.New(), in.code, in.in, "Africa/Douala", time.Now()); code(err) != in.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

const apperrBad = string(apperr.CodeBadRequest)

func TestEditArchiveReactivate(t *testing.T) {
	c, _ := New(uuid.New(), "MAIN", Input{NameEN: "Main", NameFR: "Principal", Town: "Buea"}, "Africa/Douala", time.Now())
	if changed, err := c.Edit(ptr("Main"), nil, nil, nil); err != nil || changed || c.Version != 1 {
		t.Fatalf("no-op edit: %v %v", changed, err)
	}
	if _, err := c.Edit(nil, nil, nil, ptr("Nowhere/Town")); code(err) != "campus.invalid_time_zone" || c.TimeZone != "Africa/Douala" {
		t.Fatalf("bad edit kept: %v %+v", err, c)
	}
	if changed, err := c.Edit(nil, nil, ptr("Limbe"), nil); err != nil || !changed || c.Town != "Limbe" || c.Version != 2 {
		t.Fatalf("edit: %v %v", changed, err)
	}
	c.Units = 2
	if err := c.Archive(time.Now()); code(err) != "campus.in_use" {
		t.Fatalf("archive in use: %v", err)
	}
	c.Units = 0
	if err := c.Archive(time.Now()); err != nil || c.Status != StatusArchived || c.ArchivedAt == nil {
		t.Fatalf("archive: %v", err)
	}
	if _, err := c.Edit(nil, nil, ptr("Kumba"), nil); code(err) != "campus.wrong_status" {
		t.Fatalf("edit archived: %v", err)
	}
	if err := c.Reactivate(); err != nil || c.Status != StatusActive || c.ArchivedAt != nil || c.Version != 4 {
		t.Fatalf("reactivate: %v %+v", err, c)
	}
}

func TestCheckForUnit(t *testing.T) {
	a := Campus{ID: uuid.New(), Code: "A", Status: StatusActive}
	z := Campus{ID: uuid.New(), Code: "Z", Status: StatusArchived}
	if err := CheckForUnit([]Campus{a, z}, nil); code(err) != "campus.not_active" {
		t.Fatalf("archived new: %v", err)
	}
	if err := CheckForUnit([]Campus{a, z}, []uuid.UUID{z.ID}); err != nil {
		t.Fatalf("archived kept: %v", err)
	}
}

func TestMainCampusCantBeArchived(t *testing.T) {
	c := Campus{Status: StatusActive, IsMain: true, Version: 3}
	if err := c.Archive(time.Now()); err != ErrIsMain {
		t.Fatalf("archive main: %v", err)
	}
	c.IsMain = false
	if err := c.Archive(time.Now()); err != nil {
		t.Fatalf("archive other: %v", err)
	}
	if err := c.CanBeMain(); err == nil {
		t.Fatal("an archived campus can't be main")
	}
}
