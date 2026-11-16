package gate

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type stub struct {
	code  Code
	block bool
}

func (s stub) Code() Code { return s.code }
func (s stub) Check(context.Context, uuid.UUID, StudentAction) (*apperr.Gate, error) {
	if s.block {
		return &apperr.Gate{Code: string(s.code), Reason: "gate." + string(s.code)}, nil
	}
	return nil, nil
}

func TestEnforceReturnsGatesInListedOrder(t *testing.T) {
	r := NewRegistry()
	r.Provide(stub{WindowClosed, true})
	r.Provide(stub{StatusNotEnrolled, false})
	r.Provide(stub{HoldRegistration, true})
	r.Map(RegistrationSubmit, WindowClosed, StatusNotEnrolled, HoldRegistration)

	err := Enforce(context.Background(), r, uuid.New(), RegistrationSubmit)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Status != 409 || len(e.Gates) != 2 {
		t.Fatalf("got %v", err)
	}
	if e.Gates[0].Code != string(WindowClosed) || e.Gates[1].Code != string(HoldRegistration) {
		t.Fatalf("order: %+v", e.Gates)
	}
}

func TestValidateMissingProvider(t *testing.T) {
	r := NewRegistry()
	r.Map(RegistrationSubmit, HoldRegistration)
	if r.Validate() == nil {
		t.Fatal("want error for gate without provider")
	}
}
