// Package apperr holds every error a use case can return. HTTP maps them to
// RFC 9457 Problem Details in platform/httpx (LLD Platform §1).
package apperr

import (
	"errors"
	"time"
)

// Code is a stable, dotted error code, e.g. "registration.window_closed".
// It doubles as the i18n key for the error title.
type Code string

const (
	CodeInternal          Code = "internal"
	CodeNotFound          Code = "not_found"
	CodeAccessDenied      Code = "access.denied"
	CodeUnauthorized      Code = "auth.unauthenticated"
	CodeGateBlocked       Code = "gate.blocked"
	CodeConflict          Code = "conflict.stale_version"
	CodeTenantMismatch    Code = "tenancy.mismatch"
	CodeTenantUnavailable Code = "tenancy.unavailable"
	CodeIdempotencyReused Code = "idempotency.key_reused"
	CodeBadRequest        Code = "request.invalid"
	CodeNotImplemented    Code = "not_implemented"
	CodeNoAccount         Code = "identity.no_account"
	CodeAccountDisabled   Code = "identity.account_disabled"
)

type Error struct {
	Code   Code
	Status int            // HTTP status to use
	Params map[string]any // for i18n templating, never sensitive data
	Gates  []Gate         // filled when an eligibility check fails (ADR-008)
	Err    error          // wrapped cause, never shown to clients
}

func (e *Error) Error() string {
	if e.Err != nil {
		return string(e.Code) + ": " + e.Err.Error()
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error { return e.Err }

// Wrap attaches a cause for logs; the client still only sees the code.
func (e *Error) Wrap(err error) *Error { c := *e; c.Err = err; return &c }

// Gate is defined here (not in package gate) so that gate imports apperr, never the reverse.
// The struct tags also describe Gate in the generated OpenAPI document: it is the
// shape clients share between holds and eligibility.
type Gate struct {
	Code    string       `json:"code" example:"hold.registration"`
	Reason  string       `json:"reason" example:"hold.registration.unpaid_instalment" doc:"i18n key"`
	OpensAt *time.Time   `json:"opensAt,omitempty"`
	Clear   *ClearAction `json:"clear,omitempty"`
}

// ClearAction is what the student can do to clear the gate.
type ClearAction struct {
	Type   string         `json:"type" example:"pay_instalment" doc:"pay_instalment, open_request, return_books, ..."`
	Params map[string]any `json:"params,omitempty" doc:"e.g. seq and amount for pay_instalment"`
}

func NotFound(c Code) *Error                  { return &Error{Code: c, Status: 404} }
func Conflict(c Code) *Error                  { return &Error{Code: c, Status: 409} }
func Invalid(c Code, p map[string]any) *Error { return &Error{Code: c, Status: 422, Params: p} }
func Forbidden() *Error                       { return &Error{Code: CodeAccessDenied, Status: 403} }
func Unauthorized() *Error                    { return &Error{Code: CodeUnauthorized, Status: 401} }
func Blocked(g []Gate) *Error                 { return &Error{Code: CodeGateBlocked, Status: 409, Gates: g} }
func NotImplemented() *Error                  { return &Error{Code: CodeNotImplemented, Status: 501} }
func Internal(err error) *Error               { return &Error{Code: CodeInternal, Status: 500, Err: err} }

// As extracts an *Error from err; any other error becomes an internal error.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal(err)
}
