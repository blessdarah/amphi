package financehttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/platform/money"
)

// ---------- wire types: waivers ----------

type FeeWaiver struct {
	ID           string     `json:"id" format:"uuid"`
	InvoiceID    string     `json:"invoiceId" format:"uuid"`
	Student      FeeStudent `json:"student"`
	Lines        []string   `json:"lines" doc:"Fee items covered; penalty covers every late penalty"`
	Percent      *float64   `json:"percent,omitempty" doc:"When asked as a percentage of the lines"`
	Amount       int64      `json:"amount"`
	Sponsor      string     `json:"sponsor"`
	Reason       string     `json:"reason"`
	Status       string     `json:"status" enum:"requested,approved,rejected"`
	RequestedBy  string     `json:"requestedBy" format:"uuid"`
	RequestedAt  time.Time  `json:"requestedAt"`
	DecidedBy    *string    `json:"decidedBy,omitempty" format:"uuid"`
	DecidedAt    *time.Time `json:"decidedAt,omitempty"`
	RejectReason string     `json:"rejectReason,omitempty"`
	Limit        int64      `json:"limit" doc:"The most it could be now (what the covered lines still owe); 0 in lists"`
	CanDecide    bool       `json:"canDecide" doc:"The caller may approve or reject it"`
	Version      int        `json:"version"`
}

type FeeWaiverOutput struct{ Body FeeWaiver }

type RequestFeeWaiverInput struct {
	InvoiceID string `path:"invoiceId" format:"uuid"`
	Body      struct {
		Lines   []string `json:"lines" minItems:"1" maxItems:"10" doc:"Fee item codes, or penalty"`
		Amount  int64    `json:"amount,omitempty" minimum:"0" doc:"Whole XAF francs; or give percent"`
		Percent float64  `json:"percent,omitempty" minimum:"0" maximum:"100" doc:"Of the covered lines, at most two decimals"`
		Sponsor string   `json:"sponsor" minLength:"1" maxLength:"120"`
		Reason  string   `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type ListFeeWaiversInput struct {
	Status    string `query:"status" enum:"requested,approved,rejected"`
	InvoiceID string `query:"invoiceId" format:"uuid"`
	StudentID string `query:"studentId" format:"uuid"`
}

type ListFeeWaiversOutput struct {
	Body struct {
		Items []FeeWaiver `json:"items"`
	}
}

type FeeDecideInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		Version int `json:"version" minimum:"1"`
	}
}

type FeeDecideWithReasonInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Required to reject or return; optional to revoke when a Dean asked"`
	}
}

// ---------- wire types: scholarships ----------

type ScholarshipEligibility struct {
	MinLevel   *int     `json:"minLevel,omitempty" minimum:"100" maximum:"900" multipleOf:"100"`
	MaxLevel   *int     `json:"maxLevel,omitempty" minimum:"100" maximum:"900" multipleOf:"100"`
	Faculties  []string `json:"faculties" doc:"Faculty ids; empty: any"`
	Programmes []string `json:"programmes" doc:"Programme ids; empty: any"`
	Categories []string `json:"categories" doc:"Student categories; empty: any"`
	Sex        string   `json:"sex,omitempty" enum:"female,male"`
	MinCGPA    *float64 `json:"minCgpa,omitempty" minimum:"0" maximum:"4" doc:"Stored; checked after results (M15)"`
}

type ScholarshipSchemeBody struct {
	Code        string                 `json:"code" pattern:"^[A-Z0-9][A-Z0-9-]{1,19}$" example:"VCM"`
	Name        string                 `json:"name" minLength:"2" maxLength:"120"`
	Type        string                 `json:"type" enum:"percent,fixed,full"`
	Value       float64                `json:"value" minimum:"0" doc:"percent: 0–100 (two decimals); fixed: whole XAF; full: ignored"`
	Items       []string               `json:"items" minItems:"1" doc:"Fee items covered; penalty covers late penalties"`
	Eligibility ScholarshipEligibility `json:"eligibility"`
	Renewal     string                 `json:"renewal,omitempty" enum:"none,yearly,yearly_cgpa"`
	BudgetCap   int64                  `json:"budgetCap,omitempty" minimum:"0" doc:"Per academic year, whole XAF; 0: no cap"`
	FundedBy    string                 `json:"fundedBy,omitempty" maxLength:"120" doc:"Empty: the university; else the sponsor"`
}

type ScholarshipScheme struct {
	ID           string                 `json:"id" format:"uuid"`
	Code         string                 `json:"code"`
	Name         string                 `json:"name"`
	Type         string                 `json:"type" enum:"percent,fixed,full"`
	Value        float64                `json:"value" doc:"percent: 0–100; fixed: whole XAF; full: 0"`
	Items        []string               `json:"items"`
	Eligibility  ScholarshipEligibility `json:"eligibility"`
	Renewal      string                 `json:"renewal" enum:"none,yearly,yearly_cgpa"`
	BudgetCap    int64                  `json:"budgetCap" doc:"0: no cap"`
	FundedBy     string                 `json:"fundedBy"`
	Status       string                 `json:"status" enum:"draft,pending,active,archived"`
	ReturnReason string                 `json:"returnReason,omitempty"`
	SubmittedBy  *string                `json:"submittedBy,omitempty" format:"uuid"`
	SubmittedAt  *time.Time             `json:"submittedAt,omitempty"`
	ApprovedBy   *string                `json:"approvedBy,omitempty" format:"uuid"`
	ApprovedAt   *time.Time             `json:"approvedAt,omitempty"`
	ArchivedAt   *time.Time             `json:"archivedAt,omitempty"`
	Spent        int64                  `json:"spent" doc:"Approved awards this year"`
	Pending      int64                  `json:"pending" doc:"Nominations waiting for the Bursar"`
	Left         *int64                 `json:"left,omitempty" doc:"Budget left this year; absent: no cap"`
	Recipients   int                    `json:"recipients"`
	Nominations  int                    `json:"nominations"`
	AtCap        bool                   `json:"atCap"`
	CanManage    bool                   `json:"canManage"`
	CanApprove   bool                   `json:"canApprove"`
	CanNominate  bool                   `json:"canNominate"`
	Version      int                    `json:"version"`
	CreatedAt    time.Time              `json:"createdAt"`
	UpdatedAt    time.Time              `json:"updatedAt"`
}

type ScholarshipSchemeOutput struct{ Body ScholarshipScheme }

type CreateScholarshipSchemeInput struct{ Body ScholarshipSchemeBody }

type UpdateScholarshipSchemeInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		ScholarshipSchemeBody
		Version int `json:"version" minimum:"1"`
	}
}

type ListScholarshipSchemesInput struct {
	Status string `query:"status" enum:"draft,pending,active,archived"`
}

type ListScholarshipSchemesOutput struct {
	Body struct {
		Items    []ScholarshipScheme `json:"items"`
		Counts   map[string]int      `json:"counts" doc:"Schemes per status"`
		Budgeted int64               `json:"budgeted" doc:"The caps of the active schemes"`
		AtCap    int                 `json:"atCap"`
		Waiting  int                 `json:"waiting" doc:"Pending for the Vice-Chancellor"`
	}
}

type ScholarshipIDInput struct {
	ID string `path:"id" format:"uuid"`
}

type ScholarshipMatchCountInput struct{ Body ScholarshipEligibility }

type ScholarshipMatchCountOutput struct {
	Body struct {
		Count int `json:"count" doc:"Current students meeting the conditions now (CGPA aside)"`
	}
}

type ScholarshipAward struct {
	ID                string     `json:"id" format:"uuid"`
	SchemeID          string     `json:"schemeId" format:"uuid"`
	SchemeCode        string     `json:"schemeCode"`
	SchemeName        string     `json:"schemeName"`
	NominationID      string     `json:"nominationId" format:"uuid"`
	Student           FeeStudent `json:"student"`
	Amount            int64      `json:"amount" doc:"The discount: estimated at nomination, as applied once on an invoice"`
	OverBudget        bool       `json:"overBudget"`
	Status            string     `json:"status" enum:"nominated,approved,rejected,revoked"`
	NominatedBy       string     `json:"nominatedBy" format:"uuid"`
	DecidedBy         *string    `json:"decidedBy,omitempty" format:"uuid"`
	DecidedAt         *time.Time `json:"decidedAt,omitempty"`
	RejectReason      string     `json:"rejectReason,omitempty"`
	RevokeRequestedBy *string    `json:"revokeRequestedBy,omitempty" format:"uuid"`
	RevokeRequestedAt *time.Time `json:"revokeRequestedAt,omitempty"`
	RevokeReason      string     `json:"revokeReason,omitempty"`
	RevokedAt         *time.Time `json:"revokedAt,omitempty"`
	InvoiceID         *string    `json:"invoiceId,omitempty" format:"uuid"`
	OtherAwards       []string   `json:"otherAwards" doc:"The student's other live awards this year"`
	Version           int        `json:"version"`
	CreatedAt         time.Time  `json:"createdAt"`
}

type ScholarshipAwardOutput struct{ Body ScholarshipAward }

type ScholarshipRecipientsInput struct {
	ID             string `path:"id" format:"uuid"`
	AcademicYearID string `query:"academicYearId" format:"uuid" doc:"Default: the current year"`
	Status         string `query:"status" enum:"nominated,approved,rejected,revoked" doc:"Default: all"`
}

type ScholarshipAwardsOutput struct {
	Body struct {
		Items []ScholarshipAward `json:"items"`
	}
}

type NominateScholarshipInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		StudentIDs []string `json:"studentIds" minItems:"1" maxItems:"200"`
		Note       string   `json:"note,omitempty" maxLength:"2000"`
	}
}

type ScholarshipNomination struct {
	ID          string             `json:"id" format:"uuid"`
	SchemeID    string             `json:"schemeId" format:"uuid"`
	SchemeCode  string             `json:"schemeCode"`
	SchemeName  string             `json:"schemeName"`
	FacultyID   string             `json:"facultyId" format:"uuid"`
	Note        string             `json:"note"`
	NominatedBy string             `json:"nominatedBy" format:"uuid"`
	NominatedAt time.Time          `json:"nominatedAt"`
	Awards      []ScholarshipAward `json:"awards"`
	Waiting     int                `json:"waiting" doc:"Nominations still to decide"`
	Needed      int64              `json:"needed" doc:"What the waiting ones would cost"`
	BudgetLeft  *int64             `json:"budgetLeft,omitempty" doc:"The scheme's budget left this year; absent: no cap"`
}

type ScholarshipNominationOutput struct{ Body ScholarshipNomination }

type NominateScholarshipOutput struct {
	Body struct {
		Nomination ScholarshipNomination `json:"nomination"`
		OverBudget bool                  `json:"overBudget" doc:"These awards take the scheme past its budget (allowed, flagged)"`
	}
}

type ScholarshipNominationQueueOutput struct {
	Body struct {
		Items []ScholarshipNomination `json:"items"`
	}
}

type DecideScholarshipAwardsInput struct {
	Body struct {
		AwardIDs []string `json:"awardIds" minItems:"1" maxItems:"200"`
		Reason   string   `json:"reason,omitempty" maxLength:"500" doc:"Rejecting only"`
	}
}

type ScholarshipAwardOutcome struct {
	AwardID          string            `json:"awardId" format:"uuid"`
	ScholarshipAward *ScholarshipAward `json:"award,omitempty"`
	Error            string            `json:"error,omitempty" doc:"An error code when this one wasn't done"`
}

type DecideScholarshipAwardsOutput struct {
	Body struct {
		Items []ScholarshipAwardOutcome `json:"items"`
	}
}

// ---------- operations ----------

// RegisterRelief adds waivers and scholarships (M17 second slice, P2-11) to api.
func RegisterRelief(api huma.API, svc *fee.Service) {
	op := func(id, method, path, tag, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tag},
			Metadata: map[string]any{"module": "M17"}, Summary: summary, Errors: structureErrors}
	}
	oneWaiver := func(w fee.WaiverItem, err error) (*FeeWaiverOutput, error) {
		if err != nil {
			return nil, err
		}
		return &FeeWaiverOutput{Body: toWaiver(w)}, nil
	}
	oneScheme := func(v fee.SchemeView, err error) (*ScholarshipSchemeOutput, error) {
		if err != nil {
			return nil, err
		}
		return &ScholarshipSchemeOutput{Body: toScheme(v)}, nil
	}
	oneAward := func(v fee.AwardView, err error) (*ScholarshipAwardOutput, error) {
		if err != nil {
			return nil, err
		}
		return &ScholarshipAwardOutput{Body: toAward(v)}, nil
	}

	// waivers
	req := op("requestWaiver", http.MethodPost, "/v1/invoices/{invoiceId}/waivers", tagWaivers, "Request a waiver on an invoice (Bursar, cashier)")
	req.DefaultStatus = http.StatusCreated
	req.Description = "An amount or a percentage of the covered lines. `waiver.exceeds_balance` (409, `params.limit`): more than the lines still owe."
	huma.Register(api, req, func(ctx context.Context, in *RequestFeeWaiverInput) (*FeeWaiverOutput, error) {
		return oneWaiver(svc.RequestWaiver(ctx, fee.WaiverInput{InvoiceID: uuid.MustParse(in.InvoiceID), Lines: in.Body.Lines,
			Amount: money.XAF(in.Body.Amount), PercentBP: int(in.Body.Percent*100 + 0.5), Sponsor: in.Body.Sponsor, Reason: in.Body.Reason}))
	})
	huma.Register(api, op("listWaivers", http.MethodGet, "/v1/waivers", tagWaivers, "List waivers, newest first (Bursar, cashier)"),
		func(ctx context.Context, in *ListFeeWaiversInput) (*ListFeeWaiversOutput, error) {
			f := fee.WaiverFilter{InvoiceID: optID(in.InvoiceID), StudentID: optID(in.StudentID)}
			if in.Status != "" {
				st := fee.WaiverStatus(in.Status)
				f.Status = &st
			}
			ws, err := svc.ListWaivers(ctx, f)
			if err != nil {
				return nil, err
			}
			out := &ListFeeWaiversOutput{}
			out.Body.Items = toWaivers(ws)
			return out, nil
		})
	huma.Register(api, op("listPendingWaivers", http.MethodGet, "/v1/waivers/pending", tagWaivers, "Waivers waiting on me (Bursar; not my own requests)"),
		func(ctx context.Context, _ *struct{}) (*ListFeeWaiversOutput, error) {
			ws, err := svc.PendingWaivers(ctx)
			if err != nil {
				return nil, err
			}
			out := &ListFeeWaiversOutput{}
			out.Body.Items = toWaivers(ws)
			return out, nil
		})
	approve := op("approveWaiver", http.MethodPost, "/v1/waivers/{id}/approve", tagWaivers, "Approve a waiver (Bursar, not the requester)")
	approve.Description = "`waiver.same_user` (409): you requested it. Checked again against what the lines still owe."
	huma.Register(api, approve, func(ctx context.Context, in *FeeDecideInput) (*FeeWaiverOutput, error) {
		return oneWaiver(svc.ApproveWaiver(ctx, uuid.MustParse(in.ID), in.Body.Version))
	})
	huma.Register(api, op("rejectWaiver", http.MethodPost, "/v1/waivers/{id}/reject", tagWaivers, "Reject a waiver with a reason (Bursar, not the requester)"),
		func(ctx context.Context, in *FeeDecideWithReasonInput) (*FeeWaiverOutput, error) {
			return oneWaiver(svc.RejectWaiver(ctx, uuid.MustParse(in.ID), in.Body.Version, in.Body.Reason))
		})

	// schemes
	huma.Register(api, op("listScholarshipSchemes", http.MethodGet, "/v1/scholarship-schemes", tagScholarships, "List scholarship schemes with this year's budget (Bursar, VC, Dean)"),
		func(ctx context.Context, in *ListScholarshipSchemesInput) (*ListScholarshipSchemesOutput, error) {
			var st *fee.SchemeStatus
			if in.Status != "" {
				s := fee.SchemeStatus(in.Status)
				st = &s
			}
			l, err := svc.ListSchemes(ctx, st)
			if err != nil {
				return nil, err
			}
			out := &ListScholarshipSchemesOutput{}
			out.Body.Items, out.Body.Counts = make([]ScholarshipScheme, 0, len(l.Items)), map[string]int{}
			for _, v := range l.Items {
				out.Body.Items = append(out.Body.Items, toScheme(v))
			}
			for _, s := range fee.SchemeStatuses {
				out.Body.Counts[string(s)] = l.Counts[s]
			}
			out.Body.Budgeted, out.Body.AtCap, out.Body.Waiting = int64(l.Budgeted), l.AtCap, l.Waiting
			return out, nil
		})
	create := op("createScholarshipScheme", http.MethodPost, "/v1/scholarship-schemes", tagScholarships, "Draft a scholarship scheme (Bursar)")
	create.DefaultStatus = http.StatusCreated
	huma.Register(api, create, func(ctx context.Context, in *CreateScholarshipSchemeInput) (*ScholarshipSchemeOutput, error) {
		return oneScheme(svc.CreateScheme(ctx, fromScheme(in.Body)))
	})
	huma.Register(api, op("countScholarshipMatches", http.MethodPost, "/v1/scholarship-schemes/match-count", tagScholarships, "How many current students meet these conditions now"),
		func(ctx context.Context, in *ScholarshipMatchCountInput) (*ScholarshipMatchCountOutput, error) {
			n, err := svc.MatchCount(ctx, fromEligibility(in.Body))
			if err != nil {
				return nil, err
			}
			out := &ScholarshipMatchCountOutput{}
			out.Body.Count = n
			return out, nil
		})
	huma.Register(api, op("getScholarshipScheme", http.MethodGet, "/v1/scholarship-schemes/{id}", tagScholarships, "Get a scholarship scheme (Bursar, VC, Dean)"),
		func(ctx context.Context, in *ScholarshipIDInput) (*ScholarshipSchemeOutput, error) {
			return oneScheme(svc.GetScheme(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, op("updateScholarshipScheme", http.MethodPut, "/v1/scholarship-schemes/{id}", tagScholarships, "Change a draft scheme (Bursar)"),
		func(ctx context.Context, in *UpdateScholarshipSchemeInput) (*ScholarshipSchemeOutput, error) {
			return oneScheme(svc.UpdateScheme(ctx, uuid.MustParse(in.ID), in.Body.Version, fromScheme(in.Body.ScholarshipSchemeBody)))
		})
	huma.Register(api, op("submitScholarshipScheme", http.MethodPost, "/v1/scholarship-schemes/{id}/submit", tagScholarships, "Send a draft scheme to the Vice-Chancellor (Bursar)"),
		func(ctx context.Context, in *FeeDecideInput) (*ScholarshipSchemeOutput, error) {
			return oneScheme(svc.SubmitScheme(ctx, uuid.MustParse(in.ID), in.Body.Version))
		})
	appr := op("approveScholarshipScheme", http.MethodPost, "/v1/scholarship-schemes/{id}/approve", tagScholarships, "Approve a submitted scheme (Vice-Chancellor, not the submitter)")
	appr.Description = "`scholarship.same_user` (409): you submitted it."
	huma.Register(api, appr, func(ctx context.Context, in *FeeDecideInput) (*ScholarshipSchemeOutput, error) {
		return oneScheme(svc.ApproveScheme(ctx, uuid.MustParse(in.ID), in.Body.Version))
	})
	huma.Register(api, op("returnScholarshipScheme", http.MethodPost, "/v1/scholarship-schemes/{id}/return", tagScholarships, "Return a submitted scheme with a reason (Vice-Chancellor)"),
		func(ctx context.Context, in *FeeDecideWithReasonInput) (*ScholarshipSchemeOutput, error) {
			return oneScheme(svc.ReturnScheme(ctx, uuid.MustParse(in.ID), in.Body.Version, in.Body.Reason))
		})
	huma.Register(api, op("archiveScholarshipScheme", http.MethodPost, "/v1/scholarship-schemes/{id}/archive", tagScholarships, "Archive a scheme: no more nominations (Bursar)"),
		func(ctx context.Context, in *FeeDecideInput) (*ScholarshipSchemeOutput, error) {
			return oneScheme(svc.ArchiveScheme(ctx, uuid.MustParse(in.ID), in.Body.Version))
		})
	huma.Register(api, op("listScholarshipRecipients", http.MethodGet, "/v1/scholarship-schemes/{id}/recipients", tagScholarships, "A scheme's awards for a year (Bursar, VC; a Dean their faculty's)"),
		func(ctx context.Context, in *ScholarshipRecipientsInput) (*ScholarshipAwardsOutput, error) {
			var sts []fee.AwardStatus
			if in.Status != "" {
				sts = []fee.AwardStatus{fee.AwardStatus(in.Status)}
			}
			as, err := svc.SchemeRecipients(ctx, uuid.MustParse(in.ID), optID(in.AcademicYearID), sts)
			if err != nil {
				return nil, err
			}
			out := &ScholarshipAwardsOutput{}
			out.Body.Items = toAwards(as)
			return out, nil
		})

	// awards
	nominate := op("nominateScholarship", http.MethodPost, "/v1/scholarship-schemes/{id}/nominations", tagScholarships, "Nominate students of my faculty (Dean)")
	nominate.DefaultStatus = http.StatusCreated
	nominate.Description = "Students of one faculty, enrolled this year, meeting the scheme's conditions (CGPA aside). Over budget is allowed and flagged. " +
		"`scholarship.already_nominated`, `scholarship.not_eligible`, `scholarship.not_in_faculty` (409)."
	huma.Register(api, nominate, func(ctx context.Context, in *NominateScholarshipInput) (*NominateScholarshipOutput, error) {
		ids := make([]uuid.UUID, 0, len(in.Body.StudentIDs))
		for _, s := range in.Body.StudentIDs {
			ids = append(ids, uuid.MustParse(s))
		}
		r, err := svc.Nominate(ctx, fee.NominateInput{SchemeID: uuid.MustParse(in.ID), StudentIDs: ids, Note: in.Body.Note})
		if err != nil {
			return nil, err
		}
		out := &NominateScholarshipOutput{}
		out.Body.OverBudget = r.OverBudget
		out.Body.Nomination = ScholarshipNomination{ID: r.Nomination.ID.String(), SchemeID: r.Nomination.SchemeID.String(),
			FacultyID: r.Nomination.FacultyID.String(), Note: r.Nomination.Note, NominatedBy: r.Nomination.NominatedBy.String(),
			NominatedAt: r.Nomination.NominatedAt, Awards: toAwards(r.Awards), Waiting: len(r.Awards)}
		if len(r.Awards) > 0 {
			out.Body.Nomination.SchemeCode, out.Body.Nomination.SchemeName = r.Awards[0].SchemeCode, r.Awards[0].SchemeName
		}
		for _, a := range r.Awards {
			out.Body.Nomination.Needed += int64(a.Amount)
		}
		return out, nil
	})
	huma.Register(api, op("listScholarshipNominations", http.MethodGet, "/v1/scholarship-nominations", tagScholarships, "ScholarshipNomination batches waiting for the Bursar (a Dean: their faculty's)"),
		func(ctx context.Context, _ *struct{}) (*ScholarshipNominationQueueOutput, error) {
			ns, err := svc.NominationQueue(ctx)
			if err != nil {
				return nil, err
			}
			out := &ScholarshipNominationQueueOutput{}
			out.Body.Items = make([]ScholarshipNomination, 0, len(ns))
			for _, n := range ns {
				out.Body.Items = append(out.Body.Items, toNomination(n))
			}
			return out, nil
		})
	huma.Register(api, op("getScholarshipNomination", http.MethodGet, "/v1/scholarship-nominations/{id}", tagScholarships, "One nomination batch with its awards"),
		func(ctx context.Context, in *ScholarshipIDInput) (*ScholarshipNominationOutput, error) {
			n, err := svc.GetNomination(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, err
			}
			return &ScholarshipNominationOutput{Body: toNomination(n)}, nil
		})
	decide := func(ctx context.Context, in *DecideScholarshipAwardsInput, approve bool) (*DecideScholarshipAwardsOutput, error) {
		ids := make([]uuid.UUID, 0, len(in.Body.AwardIDs))
		for _, s := range in.Body.AwardIDs {
			ids = append(ids, uuid.MustParse(s))
		}
		var rs []fee.AwardOutcome
		var err error
		if approve {
			rs, err = svc.ApproveAwards(ctx, ids)
		} else {
			rs, err = svc.RejectAwards(ctx, ids, in.Body.Reason)
		}
		if err != nil {
			return nil, err
		}
		out := &DecideScholarshipAwardsOutput{}
		out.Body.Items = make([]ScholarshipAwardOutcome, 0, len(rs))
		for _, r := range rs {
			o := ScholarshipAwardOutcome{AwardID: r.AwardID.String(), Error: r.Error}
			if r.Award != nil {
				a := toAward(*r.Award)
				o.ScholarshipAward = &a
			}
			out.Body.Items = append(out.Body.Items, o)
		}
		return out, nil
	}
	approveAwards := op("approveScholarshipAwards", http.MethodPost, "/v1/scholarship-awards/approve", tagScholarships, "Approve nominations (Bursar, not the nominator)")
	approveAwards.Description = "Each approved award becomes a discount line on the student's invoice for the year (or when it is issued). Each award is decided on its own: see `error`."
	huma.Register(api, approveAwards, func(ctx context.Context, in *DecideScholarshipAwardsInput) (*DecideScholarshipAwardsOutput, error) {
		return decide(ctx, in, true)
	})
	huma.Register(api, op("rejectScholarshipAwards", http.MethodPost, "/v1/scholarship-awards/reject", tagScholarships, "Reject nominations: not selected (Bursar)"),
		func(ctx context.Context, in *DecideScholarshipAwardsInput) (*DecideScholarshipAwardsOutput, error) {
			return decide(ctx, in, false)
		})
	huma.Register(api, op("requestScholarshipRevoke", http.MethodPost, "/v1/scholarship-awards/{id}/request-revoke", tagScholarships, "Ask the Bursar to revoke an award (Dean of the student's faculty)"),
		func(ctx context.Context, in *FeeDecideWithReasonInput) (*ScholarshipAwardOutput, error) {
			return oneAward(svc.RequestRevoke(ctx, uuid.MustParse(in.ID), in.Body.Version, in.Body.Reason))
		})
	revoke := op("revokeScholarshipAward", http.MethodPost, "/v1/scholarship-awards/{id}/revoke", tagScholarships, "Revoke an award (Bursar)")
	revoke.Description = "Its discount is given back on the invoice as a reversal line. The reason may be left out when a Dean asked."
	huma.Register(api, revoke, func(ctx context.Context, in *FeeDecideWithReasonInput) (*ScholarshipAwardOutput, error) {
		return oneAward(svc.RevokeAward(ctx, uuid.MustParse(in.ID), in.Body.Version, in.Body.Reason))
	})
}

// ---------- mapping ----------

func toWaivers(ws []fee.WaiverItem) []FeeWaiver {
	out := make([]FeeWaiver, 0, len(ws))
	for _, w := range ws {
		out = append(out, toWaiver(w))
	}
	return out
}

func toWaiver(w fee.WaiverItem) FeeWaiver {
	out := FeeWaiver{ID: w.ID.String(), InvoiceID: w.InvoiceID.String(), Student: toStudentRef(w.Student), Lines: nonNilStrings(w.Lines),
		Amount: int64(w.Amount), Sponsor: w.Sponsor, Reason: w.Reason, Status: string(w.Status), RequestedBy: w.RequestedBy.String(),
		RequestedAt: w.RequestedAt, DecidedBy: idString(w.DecidedBy), DecidedAt: w.DecidedAt, RejectReason: w.RejectReason,
		Limit: int64(w.Limit), CanDecide: w.CanDecide, Version: w.Version}
	if w.PercentBP > 0 {
		p := float64(w.PercentBP) / 100
		out.Percent = &p
	}
	return out
}

func parseIDs(ss []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ss))
	for _, s := range ss {
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func fromEligibility(e ScholarshipEligibility) fee.Eligibility {
	out := fee.Eligibility{MinLevel: e.MinLevel, MaxLevel: e.MaxLevel, Faculties: parseIDs(e.Faculties), Programmes: parseIDs(e.Programmes),
		Categories: e.Categories, Sex: e.Sex}
	if e.MinCGPA != nil {
		c := int(*e.MinCGPA*100 + 0.5)
		out.MinCGPA = &c
	}
	return out
}

func toEligibility(e fee.Eligibility) ScholarshipEligibility {
	out := ScholarshipEligibility{MinLevel: e.MinLevel, MaxLevel: e.MaxLevel, Faculties: idStrings(e.Faculties), Programmes: idStrings(e.Programmes),
		Categories: nonNilStrings(e.Categories), Sex: e.Sex}
	if e.MinCGPA != nil {
		c := float64(*e.MinCGPA) / 100
		out.MinCGPA = &c
	}
	return out
}

func fromScheme(b ScholarshipSchemeBody) fee.SchemeInput {
	value := int64(b.Value)
	if b.Type == string(fee.SchemePercent) {
		value = int64(b.Value*100 + 0.5)
	}
	return fee.SchemeInput{Code: b.Code, Name: b.Name, Type: fee.SchemeType(b.Type), Value: value, Items: b.Items,
		Eligibility: fromEligibility(b.Eligibility), Renewal: fee.Renewal(b.Renewal), BudgetCap: money.XAF(b.BudgetCap), FundedBy: b.FundedBy}
}

func toScheme(v fee.SchemeView) ScholarshipScheme {
	value := float64(v.Value)
	if v.Type == fee.SchemePercent {
		value = float64(v.Value) / 100
	}
	out := ScholarshipScheme{ID: v.ID.String(), Code: v.Code, Name: v.Name, Type: string(v.Type), Value: value, Items: nonNilStrings(v.Items),
		Eligibility: toEligibility(v.Eligibility), Renewal: string(v.Renewal), BudgetCap: int64(v.BudgetCap), FundedBy: v.FundedBy,
		Status: string(v.Status), ReturnReason: v.ReturnReason, SubmittedBy: idString(v.SubmittedBy), SubmittedAt: v.SubmittedAt,
		ApprovedBy: idString(v.ApprovedBy), ApprovedAt: v.ApprovedAt, ArchivedAt: v.ArchivedAt, Spent: int64(v.Spent),
		Pending: int64(v.Pending), Recipients: v.Recipients, Nominations: v.Nominations, AtCap: v.AtCap, CanManage: v.CanManage,
		CanApprove: v.CanApprove, CanNominate: v.CanNominate, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if v.Left != nil {
		l := int64(*v.Left)
		out.Left = &l
	}
	return out
}

func toAwards(as []fee.AwardView) []ScholarshipAward {
	out := make([]ScholarshipAward, 0, len(as))
	for _, a := range as {
		out = append(out, toAward(a))
	}
	return out
}

func toAward(a fee.AwardView) ScholarshipAward {
	return ScholarshipAward{ID: a.ID.String(), SchemeID: a.SchemeID.String(), SchemeCode: a.SchemeCode, SchemeName: a.SchemeName,
		NominationID: a.NominationID.String(), Student: toStudentRef(a.Student), Amount: int64(a.Amount), OverBudget: a.OverBudget,
		Status: string(a.Status), NominatedBy: a.NominatedBy.String(), DecidedBy: idString(a.DecidedBy), DecidedAt: a.DecidedAt,
		RejectReason: a.RejectReason, RevokeRequestedBy: idString(a.RevokeRequestedBy), RevokeRequestedAt: a.RevokeRequestedAt,
		RevokeReason: a.RevokeReason, RevokedAt: a.RevokedAt, InvoiceID: idString(a.InvoiceID), OtherAwards: nonNilStrings(a.OtherAwards),
		Version: a.Version, CreatedAt: a.CreatedAt}
}

func toNomination(n fee.NominationView) ScholarshipNomination {
	out := ScholarshipNomination{ID: n.ID.String(), SchemeID: n.SchemeID.String(), SchemeCode: n.SchemeCode, SchemeName: n.SchemeName,
		FacultyID: n.FacultyID.String(), Note: n.Note, NominatedBy: n.NominatedBy.String(), NominatedAt: n.NominatedAt,
		Awards: toAwards(n.Awards), Waiting: n.Waiting, Needed: int64(n.Needed)}
	if n.BudgetLeft != nil {
		l := int64(*n.BudgetLeft)
		out.BudgetLeft = &l
	}
	return out
}
