// Package httpx holds HTTP helpers shared by every handler: JSON, RFC 9457
// Problem Details, request IDs and the generic middleware (LLD Bootstrap §5).
package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
)

const ErrorTypeBase = "https://errors.unisys.cm/"

type Problem struct {
	Type      string         `json:"type"`
	Title     string         `json:"title"`
	Status    int            `json:"status"`
	Code      apperr.Code    `json:"code"`
	Params    map[string]any `json:"params,omitempty"`
	Gates     []apperr.Gate  `json:"gates,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}

// WriteError renders any error as Problem Details. Internal causes are logged, never sent.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e := apperr.As(err)
	if e.Status >= 500 {
		slog.ErrorContext(r.Context(), "request failed", "code", e.Code, "err", err)
	}
	p := Problem{
		Type:      ErrorTypeBase + string(e.Code),
		Title:     i18n.T(i18n.LocaleFrom(r.Context()), string(e.Code)),
		Status:    e.Status,
		Code:      e.Code,
		Params:    e.Params,
		Gates:     e.Gates,
		RequestID: RequestIDFrom(r.Context()),
	}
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
