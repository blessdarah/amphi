package server

import (
	"context"
	"net/http"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
	"unisys/internal/platform/money"
	"unisys/internal/server/gen/financeapi"
	"unisys/internal/server/gen/lifecycleapi"
)

// Generated StrictServerInterface implementations, one per bounded context.
// They only translate between generated types and service calls: no business rules here.

// mountAPI mounts every context's generated routes on mux (paths relative to /v1).
func mountAPI(mux *http.ServeMux, a *App) {
	finance := financeapi.NewStrictHandlerWithOptions(financeHTTP{a.fee, a.hold, a.payment}, nil, strictErrors())
	financeapi.HandlerWithOptions(finance, financeapi.StdHTTPServerOptions{BaseURL: "/v1", BaseRouter: mux})

	lifecycle := lifecycleapi.NewStrictHandlerWithOptions(lifecycleHTTP{a.student, a.registration}, nil, lifecycleErrors())
	lifecycleapi.HandlerWithOptions(lifecycle, lifecycleapi.StdHTTPServerOptions{BaseURL: "/v1", BaseRouter: mux})
}

// Every error leaving a handler becomes RFC 9457 Problem Details.
func strictErrors() financeapi.StrictHTTPServerOptions {
	return financeapi.StrictHTTPServerOptions{RequestErrorHandlerFunc: badRequest, ResponseErrorHandlerFunc: httpx.WriteError}
}
func lifecycleErrors() lifecycleapi.StrictHTTPServerOptions {
	return lifecycleapi.StrictHTTPServerOptions{RequestErrorHandlerFunc: badRequest, ResponseErrorHandlerFunc: httpx.WriteError}
}
func badRequest(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, (&apperr.Error{Code: apperr.CodeBadRequest, Status: http.StatusBadRequest}).Wrap(err))
}

// ---------- finance ----------

type financeHTTP struct {
	fee     *fee.Service
	hold    *hold.Service
	payment *payment.Service
}

func (h financeHTTP) GetMyFees(ctx context.Context, _ financeapi.GetMyFeesRequestObject) (financeapi.GetMyFeesResponseObject, error) {
	v, err := h.fee.MyFees(ctx)
	if err != nil {
		return nil, err
	}
	out := financeapi.GetMyFees200JSONResponse{ActiveHolds: v.ActiveHolds, Invoices: []financeapi.Invoice{}}
	var total money.XAF
	for _, inv := range v.Invoices {
		out.Invoices = append(out.Invoices, financeapi.Invoice{
			Id: inv.ID, Total: int64(inv.Total), Paid: int64(inv.Paid), Balance: int64(inv.Balance()),
		})
		total = total.Add(inv.Balance())
	}
	out.Balance = int64(total)
	return out, nil
}

// ---------- lifecycle ----------

type lifecycleHTTP struct {
	student      *student.Service
	registration *registration.Service
}

// TODO(M07): registration.Service.MyEligibility → gate.Registry.Check for the actor's student.
func (h lifecycleHTTP) GetMyEligibility(context.Context, lifecycleapi.GetMyEligibilityRequestObject) (lifecycleapi.GetMyEligibilityResponseObject, error) {
	return nil, apperr.NotImplemented()
}
