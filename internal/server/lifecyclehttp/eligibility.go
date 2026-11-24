// Package lifecyclehttp is the HTTP API for the lifecycle context (student, registration).
// The structs here are the wire shapes: huma validates requests against them and
// generates the OpenAPI document from them. No business rules live here.
package lifecyclehttp

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/gate"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/platform/apperr"
)

type EligibilityInput struct {
	Action string `query:"action" required:"true" enum:"registration.submit,adddrop.change,payment.initiate,document.upload" doc:"The action to preview"`
}

type Eligibility struct {
	Allowed bool          `json:"allowed"`
	Blocked []apperr.Gate `json:"blocked"`
}

type EligibilityOutput struct{ Body Eligibility }

// Register adds the lifecycle operations to api.
func Register(api huma.API, s *registration.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "getMyEligibility",
		Method:      http.MethodGet,
		Path:        "/v1/me/eligibility",
		Tags:        []string{tagEligibility},
		Summary:     "Preview the gates for an action (ADR-008, pattern 1)",
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, in *EligibilityInput) (*EligibilityOutput, error) {
		res, err := s.MyEligibility(ctx, gate.StudentAction(in.Action))
		if err != nil {
			return nil, err
		}
		if res.Blocked == nil {
			res.Blocked = []apperr.Gate{}
		}
		return &EligibilityOutput{Body: Eligibility{Allowed: res.Allowed, Blocked: res.Blocked}}, nil
	})
	RegisterOfferings(api, s)
	RegisterRegistration(api, s)
}
