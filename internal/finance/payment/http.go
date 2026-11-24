package payment

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
)

const maxCallbackBytes = 1 << 16

// CallbackHandler serves POST /v1/payment-callbacks/{provider}. No user and no tenant host: the
// provider's signature is verified first, then the payment says which school it belongs to.
// Once verified it answers 200, so the provider stops retrying.
func CallbackHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("provider") != s.d.Gateway.Name() {
			httpx.WriteError(w, r, apperr.NotFound(apperr.CodeNotFound))
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCallbackBytes))
		if err != nil {
			httpx.WriteError(w, r, apperr.Invalid(apperr.CodeBadRequest, nil))
			return
		}
		cb, err := s.VerifyCallback(r.Header.Get("X-Signature"), r.Header.Get("X-Timestamp"), body)
		if err != nil {
			slog.WarnContext(r.Context(), "payment callback refused", "provider", r.PathValue("provider"))
			httpx.WriteError(w, r, apperr.Unauthorized())
			return
		}
		err = s.HandleCallback(r.Context(), cb)
		switch {
		case errors.Is(err, ErrNotFound):
			slog.WarnContext(r.Context(), "payment callback for an unknown payment", "payment", cb.PaymentID)
		case err != nil: // a retry can still deliver it
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// VerifyHandler serves GET /v1/verify/receipts/{code} on a school's host, with no login
// (ADR-012). It shows only what the receipt prints.
func VerifyHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc, err := s.VerifyReceipt(r.Context(), r.PathValue("code"))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if errors.Is(err, ErrReceiptNotFound) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"result": "not_found"})
			return
		}
		if err != nil {
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": rc.Status, "number": rc.Number, "holderName": rc.HolderName,
			"matricule": rc.Matricule, "amount": int64(rc.Amount), "currency": "XAF", "issuedOn": rc.IssuedAt.UTC().Format(time.DateOnly)})
	})
}
