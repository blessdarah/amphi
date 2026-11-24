package financehttp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/finance/payment"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

// ---------- wire types ----------

type ReceiptPart struct {
	Seq    int   `json:"seq"`
	Amount int64 `json:"amount" doc:"Whole XAF francs"`
}

type ReceiptView struct {
	ID               string        `json:"id" format:"uuid"`
	Number           string        `json:"number" example:"RCT-2026-000123"`
	VerificationCode string        `json:"verificationCode"`
	HolderName       string        `json:"holderName"`
	Matricule        string        `json:"matricule"`
	Amount           int64         `json:"amount" doc:"Whole XAF francs"`
	Channel          string        `json:"channel"`
	Instalments      []ReceiptPart `json:"instalments" doc:"What the payment paid off"`
	BalanceAfter     int64         `json:"balanceAfter" doc:"Whole XAF francs"`
	Status           string        `json:"status" enum:"valid,revoked"`
	IssuedAt         time.Time     `json:"issuedAt"`
}

type PaymentView struct {
	ID            string       `json:"id" format:"uuid"`
	Amount        int64        `json:"amount" doc:"Whole XAF francs"`
	Channel       string       `json:"channel" enum:"mtn_momo,orange_money,bank_slip"`
	InstalmentSeq *int         `json:"instalmentSeq,omitempty"`
	PayerMsisdn   string       `json:"payerMsisdn,omitempty"`
	Status        string       `json:"status" enum:"initiated,pending,confirmed,failed"`
	FailureCode   *string      `json:"failureCode,omitempty"`
	ConfirmedAt   *time.Time   `json:"confirmedAt,omitempty"`
	CreatedAt     time.Time    `json:"createdAt"`
	PollAfterMs   int          `json:"pollAfterMs,omitempty" doc:"While open: when to ask again"`
	Receipt       *ReceiptView `json:"receipt,omitempty" doc:"Once confirmed and applied to the invoice"`
}

type InitiatePaymentInput struct {
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"8" maxLength:"128" doc:"One per Pay attempt: retries with the same key return the same payment"`
	Body           struct {
		InstalmentSeq *int   `json:"instalmentSeq,omitempty" minimum:"1" doc:"Default: the next unpaid instalment"`
		Channel       string `json:"channel,omitempty" enum:"mtn_momo,orange_money" doc:"Default: read from the number's prefix"`
		PayerMsisdn   string `json:"payerMsisdn" minLength:"9" maxLength:"20" example:"237670000000" doc:"May be someone else's phone"`
	}
}

type InitiatePaymentOutput struct {
	Status int
	Body   PaymentView
}

type PaymentOutput struct{ Body PaymentView }

type PaymentsOutput struct {
	Body struct {
		Items []PaymentView `json:"items"`
	}
}

type PaymentIDInput struct {
	PaymentID string `path:"paymentId" format:"uuid"`
}

type ReceiptPDFInput struct {
	ReceiptID string `path:"receiptId" format:"uuid"`
	base      string
}

// Resolve keeps the host the request came in on: the QR code points back to this school.
func (i *ReceiptPDFInput) Resolve(ctx huma.Context) []error {
	scheme := "https"
	if h, _, _ := strings.Cut(ctx.Host(), ":"); strings.HasSuffix(h, ".localhost") {
		scheme = "http"
	}
	i.base = scheme + "://" + ctx.Host()
	return nil
}

type ReceiptPDFOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

type SlipView struct {
	ID              string     `json:"id" format:"uuid"`
	StudentID       string     `json:"studentId" format:"uuid"`
	BankCode        string     `json:"bankCode" example:"AFRILAND"`
	Branch          string     `json:"branch,omitempty"`
	Reference       string     `json:"reference"`
	Amount          int64      `json:"amount" doc:"As typed by the student"`
	ConfirmedAmount *int64     `json:"confirmedAmount,omitempty" doc:"From the bank statement"`
	PaidOn          string     `json:"paidOn" format:"date"`
	Status          string     `json:"status" enum:"pending,confirmed_by_cashier,approved,rejected"`
	StudentState    string     `json:"studentState" enum:"pending,confirmed,rejected" doc:"The one state a student sees"`
	HasFile         bool       `json:"hasFile"`
	StatementRef    *string    `json:"statementRef,omitempty"`
	RejectReason    *string    `json:"rejectReason,omitempty"`
	PaymentID       *string    `json:"paymentId,omitempty" format:"uuid"`
	Version         int        `json:"version"`
	CreatedAt       time.Time  `json:"createdAt"`
	ConfirmedAt     *time.Time `json:"confirmedAt,omitempty"`
	ApprovedAt      *time.Time `json:"approvedAt,omitempty"`
}

type SlipOutput struct{ Body SlipView }

type SlipsOutput struct {
	Body struct {
		Items []SlipView `json:"items"`
	}
}

type SlipBody struct {
	BankCode  string `json:"bankCode" minLength:"2" maxLength:"20" example:"AFRILAND"`
	Branch    string `json:"branch,omitempty" maxLength:"100"`
	Reference string `json:"reference" minLength:"3" maxLength:"64"`
	Amount    int64  `json:"amount" minimum:"1" doc:"Whole XAF francs"`
	PaidOn    string `json:"paidOn" format:"date"`
	FileKey   string `json:"fileKey" minLength:"1" maxLength:"300" doc:"The key from upload-url, after uploading the photo"`
}

type SubmitSlipInput struct{ Body SlipBody }

type ResubmitSlipInput struct {
	SlipID string `path:"slipId" format:"uuid"`
	Body   struct {
		Version int `json:"version" minimum:"1"`
		SlipBody
	}
}

type SlipUploadInput struct {
	Body struct {
		ContentType string `json:"contentType" enum:"image/jpeg,image/png,application/pdf"`
	}
}

type SlipUploadOutput struct {
	Body struct {
		URL       string    `json:"url" doc:"PUT the file here, with the same Content-Type"`
		FileKey   string    `json:"fileKey"`
		ExpiresAt time.Time `json:"expiresAt"`
		MaxBytes  int       `json:"maxBytes"`
	}
}

type ListSlipsInput struct {
	Status string `query:"status" enum:"pending,confirmed_by_cashier,approved,rejected" doc:"Default: all"`
}

type SlipIDInput struct {
	SlipID string `path:"slipId" format:"uuid"`
}

type SlipFileOutput struct {
	Body struct {
		URL string `json:"url" doc:"Valid for 5 minutes"`
	}
}

type ConfirmSlipInput struct {
	SlipID string `path:"slipId" format:"uuid"`
	Body   struct {
		Version      int    `json:"version" minimum:"1"`
		StatementRef string `json:"statementRef" minLength:"1" maxLength:"64"`
		Amount       int64  `json:"amount,omitempty" minimum:"0" doc:"The statement's amount. Default: the imported line's, else what the student typed"`
	}
}

type RejectSlipInput struct {
	SlipID string `path:"slipId" format:"uuid"`
	Body   struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type ApproveSlipInput struct {
	SlipID string `path:"slipId" format:"uuid"`
	Body   struct {
		Version int `json:"version" minimum:"1"`
	}
}

type ApproveSlipsInput struct {
	Body struct {
		SlipIDs []string `json:"slipIds" minItems:"1" maxItems:"500"`
	}
}

type ApproveSlipItem struct {
	ID   string `json:"id" format:"uuid"`
	Code string `json:"code,omitempty" doc:"Why it wasn't approved; empty when it was"`
}

type ApproveSlipsOutput struct {
	Body struct {
		Items []ApproveSlipItem `json:"items"`
	}
}

type StatementRow struct {
	Reference string `json:"reference" minLength:"3" maxLength:"64"`
	Amount    int64  `json:"amount" minimum:"1"`
	PaidOn    string `json:"paidOn" format:"date"`
}

type ImportStatementInput struct {
	Body struct {
		BankCode string         `json:"bankCode" minLength:"2" maxLength:"20"`
		Lines    []StatementRow `json:"lines" minItems:"1" maxItems:"2000"`
	}
}

type ImportStatementOutput struct {
	Body struct {
		Imported   int `json:"imported"`
		Matched    int `json:"matched" doc:"Paired with a pending slip: waiting for the Bursar"`
		Unmatched  int `json:"unmatched"`
		Duplicates int `json:"duplicates" doc:"Already imported, ignored"`
	}
}

type LineView struct {
	ID         string     `json:"id" format:"uuid"`
	BankCode   string     `json:"bankCode"`
	Reference  string     `json:"reference"`
	Amount     int64      `json:"amount"`
	PaidOn     string     `json:"paidOn" format:"date"`
	Status     string     `json:"status" enum:"unmatched,matched,external,refund_requested"`
	SlipID     *string    `json:"slipId,omitempty" format:"uuid"`
	Note       string     `json:"note,omitempty"`
	Version    int        `json:"version"`
	ImportedAt time.Time  `json:"importedAt"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
}

type LineOutput struct{ Body LineView }

type LinesOutput struct {
	Body struct {
		Items []LineView `json:"items"`
	}
}

type ListLinesInput struct {
	Status string `query:"status" enum:"unmatched,matched,external,refund_requested" doc:"Default: all"`
}

type AssignLineInput struct {
	LineID string `path:"lineId" format:"uuid"`
	Body   struct {
		Version   int    `json:"version" minimum:"1"`
		StudentID string `json:"studentId" format:"uuid"`
		Reason    string `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type CloseLineInput struct {
	LineID string `path:"lineId" format:"uuid"`
	Body   struct {
		Version int    `json:"version" minimum:"1"`
		Outcome string `json:"outcome" enum:"external,refund_requested"`
		Reason  string `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type ReconciliationOutput struct {
	Body struct {
		UnmatchedLines       int        `json:"unmatchedLines"`
		OldestUnmatchedOn    *string    `json:"oldestUnmatchedOn,omitempty" format:"date"`
		SlipsToCheck         int        `json:"slipsToCheck"`
		SlipsToApprove       int        `json:"slipsToApprove"`
		OldestSlipAt         *time.Time `json:"oldestSlipAt,omitempty"`
		PaymentsPending      int        `json:"paymentsPending"`
		OldestPendingAt      *time.Time `json:"oldestPendingAt,omitempty"`
		ConfirmedToday       int        `json:"confirmedToday"`
		ConfirmedTodayAmount int64      `json:"confirmedTodayAmount" doc:"Whole XAF francs"`
	}
}

// ---------- operations ----------

var paymentErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}

// RegisterPayments adds M18: paying (S-07), bank slips (S-08), receipts (S-09) and the
// cashier's and Bursar's reconciliation (A-10).
func RegisterPayments(api huma.API, svc *payment.Service) {
	op := func(id, method, path, tag, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tag},
			Metadata: map[string]any{"module": "M18"}, Summary: summary, Errors: paymentErrors}
	}
	slip := func(b payment.BankSlip, err error) (*SlipOutput, error) {
		if err != nil {
			return nil, err
		}
		return &SlipOutput{Body: toSlip(b)}, nil
	}
	line := func(l payment.StatementLine, err error) (*LineOutput, error) {
		if err != nil {
			return nil, err
		}
		return &LineOutput{Body: toLine(l)}, nil
	}

	initiate := op("initiatePayment", http.MethodPost, "/v1/me/payments", tagPayments, "Pay an instalment by MTN MoMo or Orange Money (S-07)")
	initiate.DefaultStatus = http.StatusAccepted
	initiate.Description = "202: approve the prompt on the phone, then poll. 200: this key's payment, or the one already waiting on this instalment. " +
		"The amount is what is left on the instalment."
	initiate.Responses = map[string]*huma.Response{"200": {Description: "An existing payment"}}
	huma.Register(api, initiate, func(ctx context.Context, in *InitiatePaymentInput) (*InitiatePaymentOutput, error) {
		v, created, err := svc.Initiate(ctx, payment.InitiateInput{InstalmentSeq: in.Body.InstalmentSeq,
			Channel: payment.Channel(in.Body.Channel), PayerMSISDN: in.Body.PayerMsisdn}, in.IdempotencyKey)
		if err != nil {
			return nil, err
		}
		status := http.StatusOK
		if created {
			status = http.StatusAccepted
		}
		return &InitiatePaymentOutput{Status: status, Body: toPayment(v)}, nil
	})

	huma.Register(api, op("listMyPayments", http.MethodGet, "/v1/me/payments", tagPayments, "My payment history (S-09)"),
		func(ctx context.Context, _ *struct{}) (*PaymentsOutput, error) {
			vs, err := svc.ListMine(ctx)
			if err != nil {
				return nil, err
			}
			out := &PaymentsOutput{}
			out.Body.Items = make([]PaymentView, 0, len(vs))
			for _, v := range vs {
				out.Body.Items = append(out.Body.Items, toPayment(v))
			}
			return out, nil
		})

	huma.Register(api, op("getMyPayment", http.MethodGet, "/v1/me/payments/{paymentId}", tagPayments, "One of my payments: the polling target"),
		func(ctx context.Context, in *PaymentIDInput) (*PaymentOutput, error) {
			v, err := svc.Get(ctx, uuid.MustParse(in.PaymentID))
			if err != nil {
				return nil, err
			}
			return &PaymentOutput{Body: toPayment(v)}, nil
		})

	pdf := op("getMyReceiptPdf", http.MethodGet, "/v1/me/receipts/{receiptId}/pdf", tagPayments, "Download a receipt as a PDF with a verification QR (S-09)")
	pdf.Responses = map[string]*huma.Response{"200": {Description: "The PDF", Content: map[string]*huma.MediaType{
		"application/pdf": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}}}
	huma.Register(api, pdf, func(ctx context.Context, in *ReceiptPDFInput) (*ReceiptPDFOutput, error) {
		b, number, err := svc.MyReceiptPDF(ctx, uuid.MustParse(in.ReceiptID), in.base)
		if err != nil {
			return nil, err
		}
		return &ReceiptPDFOutput{ContentType: "application/pdf", ContentDisposition: `attachment; filename="` + number + `.pdf"`, Body: b}, nil
	})

	huma.Register(api, op("createBankSlipUpload", http.MethodPost, "/v1/me/bank-slips/upload-url", tagBankSlips, "Get a private upload link for a slip photo (S-08)"),
		func(ctx context.Context, in *SlipUploadInput) (*SlipUploadOutput, error) {
			u, err := svc.SlipUploadURL(ctx, in.Body.ContentType)
			if err != nil {
				return nil, err
			}
			out := &SlipUploadOutput{}
			out.Body.URL, out.Body.FileKey, out.Body.ExpiresAt, out.Body.MaxBytes = u.URL, u.Key, u.ExpiresAt, payment.MaxSlipBytes
			return out, nil
		})

	submit := op("submitBankSlip", http.MethodPost, "/v1/me/bank-slips", tagBankSlips, "Submit a bank slip (S-08)")
	submit.DefaultStatus = http.StatusCreated
	submit.Description = "It stays pending until a cashier confirms it and the Bursar approves it: a pending slip doesn't lift a hold."
	huma.Register(api, submit, func(ctx context.Context, in *SubmitSlipInput) (*SlipOutput, error) {
		s, err := slipInput(in.Body)
		if err != nil {
			return nil, err
		}
		return slip(svc.SubmitSlip(ctx, s))
	})

	huma.Register(api, op("listMyBankSlips", http.MethodGet, "/v1/me/bank-slips", tagBankSlips, "My bank slips"),
		func(ctx context.Context, _ *struct{}) (*SlipsOutput, error) {
			bs, err := svc.ListMySlips(ctx)
			if err != nil {
				return nil, err
			}
			return toSlips(bs), nil
		})

	huma.Register(api, op("resubmitBankSlip", http.MethodPut, "/v1/me/bank-slips/{slipId}", tagBankSlips, "Correct and resubmit a rejected slip"),
		func(ctx context.Context, in *ResubmitSlipInput) (*SlipOutput, error) {
			s, err := slipInput(in.Body.SlipBody)
			if err != nil {
				return nil, err
			}
			return slip(svc.ResubmitSlip(ctx, uuid.MustParse(in.SlipID), in.Body.Version, s))
		})

	huma.Register(api, op("listBankSlips", http.MethodGet, "/v1/bank-slips", tagReconciliation, "The slip queue, oldest first (cashier, Bursar)"),
		func(ctx context.Context, in *ListSlipsInput) (*SlipsOutput, error) {
			var st *payment.SlipStatus
			if in.Status != "" {
				x := payment.SlipStatus(in.Status)
				st = &x
			}
			bs, err := svc.ListSlips(ctx, st)
			if err != nil {
				return nil, err
			}
			return toSlips(bs), nil
		})

	huma.Register(api, op("getBankSlipFile", http.MethodGet, "/v1/bank-slips/{slipId}/file", tagReconciliation, "A short-lived link to a slip's photo (cashier, Bursar)"),
		func(ctx context.Context, in *SlipIDInput) (*SlipFileOutput, error) {
			u, err := svc.SlipFileURL(ctx, uuid.MustParse(in.SlipID))
			if err != nil {
				return nil, err
			}
			out := &SlipFileOutput{}
			out.Body.URL = u
			return out, nil
		})

	huma.Register(api, op("confirmBankSlip", http.MethodPost, "/v1/bank-slips/{slipId}/confirm", tagReconciliation, "Confirm a slip against the statement (cashier)"),
		func(ctx context.Context, in *ConfirmSlipInput) (*SlipOutput, error) {
			return slip(svc.ConfirmSlip(ctx, uuid.MustParse(in.SlipID), in.Body.Version, in.Body.StatementRef, money.XAF(in.Body.Amount)))
		})

	huma.Register(api, op("rejectBankSlip", http.MethodPost, "/v1/bank-slips/{slipId}/reject", tagReconciliation, "Reject a slip with a reason (cashier)"),
		func(ctx context.Context, in *RejectSlipInput) (*SlipOutput, error) {
			return slip(svc.RejectSlip(ctx, uuid.MustParse(in.SlipID), in.Body.Version, in.Body.Reason))
		})

	approve := op("approveBankSlip", http.MethodPost, "/v1/bank-slips/{slipId}/approve", tagReconciliation, "Approve a confirmed slip (Bursar)")
	approve.Description = "Creates the confirmed payment. Whoever confirmed the slip can't approve it: `payment.same_user` (BR-ACCESS-003)."
	huma.Register(api, approve, func(ctx context.Context, in *ApproveSlipInput) (*SlipOutput, error) {
		return slip(svc.ApproveSlip(ctx, uuid.MustParse(in.SlipID), in.Body.Version))
	})

	huma.Register(api, op("approveBankSlips", http.MethodPost, "/v1/bank-slips/approve-batch", tagReconciliation, "Approve matched slips in one go (Bursar)"),
		func(ctx context.Context, in *ApproveSlipsInput) (*ApproveSlipsOutput, error) {
			ids := make([]uuid.UUID, 0, len(in.Body.SlipIDs))
			for _, s := range in.Body.SlipIDs {
				id, err := uuid.Parse(s)
				if err != nil {
					return nil, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "slipIds", "rule": "uuids"})
				}
				ids = append(ids, id)
			}
			items, err := svc.ApproveSlips(ctx, ids)
			if err != nil {
				return nil, err
			}
			out := &ApproveSlipsOutput{}
			out.Body.Items = make([]ApproveSlipItem, 0, len(items))
			for _, x := range items {
				out.Body.Items = append(out.Body.Items, ApproveSlipItem{ID: x.ID.String(), Code: x.Code})
			}
			return out, nil
		})

	huma.Register(api, op("importBankStatement", http.MethodPost, "/v1/bank-statements", tagReconciliation, "Import statement lines and auto-match slips (cashier)"),
		func(ctx context.Context, in *ImportStatementInput) (*ImportStatementOutput, error) {
			rows := make([]payment.LineInput, 0, len(in.Body.Lines))
			for _, l := range in.Body.Lines {
				d, err := time.Parse(time.DateOnly, l.PaidOn)
				if err != nil {
					return nil, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "lines.paidOn", "rule": "a date"})
				}
				rows = append(rows, payment.LineInput{Reference: l.Reference, Amount: money.XAF(l.Amount), PaidOn: d})
			}
			r, err := svc.ImportStatement(ctx, in.Body.BankCode, rows)
			if err != nil {
				return nil, err
			}
			out := &ImportStatementOutput{}
			out.Body.Imported, out.Body.Matched, out.Body.Unmatched, out.Body.Duplicates = r.Imported, r.Matched, r.Unmatched, r.Duplicates
			return out, nil
		})

	huma.Register(api, op("listStatementLines", http.MethodGet, "/v1/bank-statement-lines", tagReconciliation, "Statement lines; status=unmatched is the queue (cashier, Bursar)"),
		func(ctx context.Context, in *ListLinesInput) (*LinesOutput, error) {
			var st *payment.LineStatus
			if in.Status != "" {
				x := payment.LineStatus(in.Status)
				st = &x
			}
			ls, err := svc.ListLines(ctx, st)
			if err != nil {
				return nil, err
			}
			out := &LinesOutput{}
			out.Body.Items = make([]LineView, 0, len(ls))
			for _, l := range ls {
				out.Body.Items = append(out.Body.Items, toLine(l))
			}
			return out, nil
		})

	huma.Register(api, op("assignStatementLine", http.MethodPost, "/v1/bank-statement-lines/{lineId}/assign", tagReconciliation, "Assign an unmatched line to a student (cashier)"),
		func(ctx context.Context, in *AssignLineInput) (*SlipOutput, error) {
			return slip(svc.AssignLine(ctx, uuid.MustParse(in.LineID), in.Body.Version, uuid.MustParse(in.Body.StudentID), in.Body.Reason))
		})

	huma.Register(api, op("closeStatementLine", http.MethodPost, "/v1/bank-statement-lines/{lineId}/close", tagReconciliation, "Mark a line as not ours, or to refund (cashier)"),
		func(ctx context.Context, in *CloseLineInput) (*LineOutput, error) {
			return line(svc.CloseLine(ctx, uuid.MustParse(in.LineID), in.Body.Version, payment.LineStatus(in.Body.Outcome), in.Body.Reason))
		})

	huma.Register(api, op("getReconciliation", http.MethodGet, "/v1/reconciliation", tagReconciliation, "Today's picture: queues and how old they are (cashier, Bursar)"),
		func(ctx context.Context, _ *struct{}) (*ReconciliationOutput, error) {
			r, err := svc.Reconciliation(ctx)
			if err != nil {
				return nil, err
			}
			out := &ReconciliationOutput{}
			b := &out.Body
			b.UnmatchedLines, b.SlipsToCheck, b.SlipsToApprove, b.PaymentsPending = r.UnmatchedLines, r.SlipsToCheck, r.SlipsToApprove, r.PaymentsPending
			b.ConfirmedToday, b.ConfirmedTodayAmount = r.ConfirmedToday, int64(r.ConfirmedTodayAmount)
			if !r.OldestUnmatched.IsZero() {
				d := r.OldestUnmatched.Format(time.DateOnly)
				b.OldestUnmatchedOn = &d
			}
			if !r.OldestSlip.IsZero() {
				b.OldestSlipAt = &r.OldestSlip
			}
			if !r.OldestPending.IsZero() {
				b.OldestPendingAt = &r.OldestPending
			}
			return out, nil
		})
}

// ---------- mapping ----------

func slipInput(b SlipBody) (payment.SlipInput, error) {
	d, err := time.Parse(time.DateOnly, b.PaidOn)
	if err != nil {
		return payment.SlipInput{}, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "paidOn", "rule": "a date"})
	}
	return payment.SlipInput{BankCode: b.BankCode, Branch: b.Branch, Reference: b.Reference, Amount: money.XAF(b.Amount), PaidOn: d, FileKey: b.FileKey}, nil
}

func toPayment(v payment.View) PaymentView {
	out := PaymentView{ID: v.ID.String(), Amount: int64(v.Amount), Channel: string(v.Channel), InstalmentSeq: v.InstalmentSeq,
		PayerMsisdn: v.PayerMSISDN, Status: string(v.Status), FailureCode: v.FailureCode, ConfirmedAt: v.ConfirmedAt, CreatedAt: v.CreatedAt}
	if v.Open() || (v.Status == payment.StatusConfirmed && v.Receipt == nil) {
		out.PollAfterMs = 3000
	}
	if r := v.Receipt; r != nil {
		parts := make([]ReceiptPart, 0, len(r.Parts))
		for _, p := range r.Parts {
			parts = append(parts, ReceiptPart{Seq: p.Seq, Amount: p.Amount})
		}
		out.Receipt = &ReceiptView{ID: r.ID.String(), Number: r.Number, VerificationCode: r.VerificationCode, HolderName: r.HolderName,
			Matricule: r.Matricule, Amount: int64(r.Amount), Channel: string(r.Channel), Instalments: parts,
			BalanceAfter: int64(r.BalanceAfter), Status: r.Status, IssuedAt: r.IssuedAt}
	}
	return out
}

func toSlips(bs []payment.BankSlip) *SlipsOutput {
	out := &SlipsOutput{}
	out.Body.Items = make([]SlipView, 0, len(bs))
	for _, b := range bs {
		out.Body.Items = append(out.Body.Items, toSlip(b))
	}
	return out
}

func toSlip(b payment.BankSlip) SlipView {
	out := SlipView{ID: b.ID.String(), StudentID: b.StudentID.String(), BankCode: b.BankCode, Branch: b.Branch, Reference: b.Reference,
		Amount: int64(b.Amount), PaidOn: b.PaidOn.Format(time.DateOnly), Status: string(b.Status), StudentState: b.StudentState(),
		HasFile: b.FileKey != nil, StatementRef: b.StatementRef, RejectReason: b.RejectReason, Version: b.Version, CreatedAt: b.CreatedAt,
		ConfirmedAt: b.ConfirmedAt, ApprovedAt: b.ApprovedAt}
	if b.ConfirmedAmount != nil {
		a := int64(*b.ConfirmedAmount)
		out.ConfirmedAmount = &a
	}
	out.PaymentID = idString(b.PaymentID)
	return out
}

func toLine(l payment.StatementLine) LineView {
	return LineView{ID: l.ID.String(), BankCode: l.BankCode, Reference: l.Reference, Amount: int64(l.Amount), PaidOn: l.PaidOn.Format(time.DateOnly),
		Status: string(l.Status), SlipID: idString(l.SlipID), Note: l.Note, Version: l.Version, ImportedAt: l.ImportedAt, ResolvedAt: l.ResolvedAt}
}
