package payment

import (
	"net/http"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
)

// CallbackHandler serves POST /v1/payment-callbacks/{provider}. No user auth:
// the provider signature is verified instead. TODO(M18).
func CallbackHandler(_ *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, apperr.NotFound(apperr.CodeNotFound))
	})
}
