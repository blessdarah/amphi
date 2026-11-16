// Package gate runs eligibility checks (ADR-008, LLD Access §4).
// Feature packages implement Provider; server/ registers them, so gate never imports a feature.
package gate

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Code string

const (
	WindowClosed                Code = "window.closed"
	StatusNotEnrolled           Code = "status.not_enrolled"
	StatusNotEnrolledOrAdmitted Code = "status.not_enrolled_or_admitted"
	StatusNotActive             Code = "status.not_active"
	HoldRegistration            Code = "hold.registration"
	BalanceOutstanding          Code = "balance.outstanding"
)

type StudentAction string

const (
	RegistrationSubmit StudentAction = "registration.submit"
	AddDropChange      StudentAction = "adddrop.change"
	PaymentInitiate    StudentAction = "payment.initiate"
	DocumentUpload     StudentAction = "document.upload"
)

// Provider answers one gate. nil gate = passes.
type Provider interface {
	Code() Code
	Check(ctx context.Context, studentID uuid.UUID, a StudentAction) (*apperr.Gate, error)
}

type Result struct {
	Allowed bool          `json:"allowed"`
	Blocked []apperr.Gate `json:"blocked"`
}

type Eligibility interface {
	Check(ctx context.Context, studentID uuid.UUID, a StudentAction) (Result, error)
}

type Registry struct {
	providers map[Code]Provider
	actions   map[StudentAction][]Code // gate list per action, in display order
}

func NewRegistry() *Registry {
	return &Registry{providers: map[Code]Provider{}, actions: map[StudentAction][]Code{}}
}

func (r *Registry) Provide(p Provider)                 { r.providers[p.Code()] = p }
func (r *Registry) Map(a StudentAction, gates ...Code) { r.actions[a] = gates }

// Check runs every gate for a, in order, and collects all blocks (not just the first).
func (r *Registry) Check(ctx context.Context, studentID uuid.UUID, a StudentAction) (Result, error) {
	res := Result{Allowed: true, Blocked: []apperr.Gate{}}
	for _, c := range r.actions[a] {
		p, ok := r.providers[c]
		if !ok {
			return Result{}, fmt.Errorf("gate: no provider for %s", c)
		}
		g, err := p.Check(ctx, studentID, a)
		if err != nil {
			return Result{}, err
		}
		if g != nil {
			res.Allowed = false
			res.Blocked = append(res.Blocked, *g)
		}
	}
	return res, nil
}

// Validate is a start-up check: every gate code in the action map has a provider.
func (r *Registry) Validate() error {
	for a, codes := range r.actions {
		for _, c := range codes {
			if _, ok := r.providers[c]; !ok {
				return fmt.Errorf("gate: action %s uses %s, which has no provider", a, c)
			}
		}
	}
	return nil
}

// ReasonKeys lists every i18n key the gates can return, for the i18n start-up check.
func (r *Registry) ReasonKeys() []string {
	var keys []string
	for c := range r.providers {
		keys = append(keys, "gate."+string(c))
	}
	return keys
}

// Enforce is called inside use cases; returns 409 gate.blocked with the gates.
func Enforce(ctx context.Context, e Eligibility, studentID uuid.UUID, a StudentAction) error {
	res, err := e.Check(ctx, studentID, a)
	if err != nil {
		return err
	}
	if !res.Allowed {
		return apperr.Blocked(res.Blocked)
	}
	return nil
}
