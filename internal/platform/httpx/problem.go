// Package httpx holds HTTP helpers shared by every handler: JSON, RFC 9457
// Problem Details, request IDs and the generic middleware (LLD Bootstrap §5).
package httpx

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
)

const ErrorTypeBase = "https://errors.unisys.cm/"

// Problem is RFC 9457 Problem Details with UniSys extensions. The struct tags also
// describe it in the generated OpenAPI document.
type Problem struct {
	Type      string         `json:"type" format:"uri" example:"https://errors.unisys.cm/gate.blocked"`
	Title     string         `json:"title" doc:"Localised (EN/FR) from the request locale"`
	Status    int            `json:"status"`
	Code      apperr.Code    `json:"code" example:"gate.blocked" doc:"Stable error code; clients switch on this"`
	Params    map[string]any `json:"params,omitempty"`
	Gates     []apperr.Gate  `json:"gates,omitempty" doc:"What blocks the action and how to clear it (gate.blocked)"`
	Errors    []FieldError   `json:"errors,omitempty" doc:"Which request fields are invalid (request.invalid)"`
	RequestID string         `json:"requestId,omitempty"`
}

// FieldError points at one invalid part of a request.
type FieldError struct {
	Location string `json:"location,omitempty" example:"body.credits" doc:"Where the problem is: path., query., header. or body."`
	Message  string `json:"message" example:"expected number <= 12"`
}

// NewProblem builds Problem Details for err in the request's locale. Internal causes are logged, never sent.
func NewProblem(ctx context.Context, err error) Problem {
	e := apperr.As(err)
	if e.Status >= 500 {
		slog.ErrorContext(ctx, "request failed", "code", e.Code, "err", err)
	}
	return Problem{
		Type:      ErrorTypeBase + string(e.Code),
		Title:     i18n.T(i18n.LocaleFrom(ctx), string(e.Code)),
		Status:    e.Status,
		Code:      e.Code,
		Params:    e.Params,
		Gates:     e.Gates,
		RequestID: RequestIDFrom(ctx),
	}
}

// WriteError renders any error as Problem Details.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	p := NewProblem(r.Context(), err)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// WriteJSON writes v with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
