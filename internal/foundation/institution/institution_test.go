package institution

import (
	"errors"
	"reflect"
	"testing"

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
	for _, err := range []error{ErrNotOnboarding, notReady(nil)} {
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
