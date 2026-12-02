package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/foundation/inbox"
)

// ---------- wire types ----------

type InboxItem struct {
	Kind       string    `json:"kind" enum:"faculty_proposal,head_appointment,curriculum,academic_rules,offerings,status_request,status_record,record_correction,student_document,late_registration,over_credit,slip_check,slip_approval,marks_sheet,deliberation,document_request,grade_appeal,resit_sheet"`
	Group      string    `json:"group" enum:"marks,academics,students,money"`
	ID         string    `json:"id" format:"uuid" doc:"The record to decide; offerings: the department"`
	Version    int       `json:"version,omitempty" doc:"Send back when deciding"`
	Subject    string    `json:"subject" example:"Ndi Clovis Tamfu" doc:"Who or what it is about"`
	Detail     string    `json:"detail,omitempty" example:"suspend" doc:"What is asked, in the module's words"`
	Reference  string    `json:"reference,omitempty" example:"UBa24SC001" doc:"A code people quote: a matricule, a unit code, a slip reference"`
	ScopeID    string    `json:"scopeId,omitempty" format:"uuid" doc:"The unit it concerns"`
	SemesterID string    `json:"semesterId,omitempty" format:"uuid"`
	FromID     string    `json:"fromId,omitempty" format:"uuid" doc:"Who asked; absent when a student or the system did"`
	FromName   string    `json:"fromName,omitempty"`
	Since      time.Time `json:"since" doc:"When it started waiting on a decision"`
	Due        time.Time `json:"due" doc:"Since plus the target for its kind"`
	When       string    `json:"when" enum:"overdue,today,this_week,later"`
	Bulk       bool      `json:"bulk" doc:"Low-risk kind: the module's page decides many at once"`
	Href       string    `json:"href" doc:"Where it is decided (a staff page, or the API for curricula)"`
}

type InboxBox struct {
	Items       []InboxItem    `json:"items" doc:"Most urgent first"`
	Total       int            `json:"total" doc:"Everything waiting on you, before filters"`
	Overdue     int            `json:"overdue"`
	ByGroup     map[string]int `json:"byGroup"`
	ByKind      map[string]int `json:"byKind"`
	Unavailable []string       `json:"unavailable,omitempty" doc:"Steps that failed to answer: their items may be missing"`
}

type InboxInput struct {
	Group string `query:"group" enum:"marks,academics,students,money"`
	Kind  string `query:"kind" enum:"faculty_proposal,head_appointment,curriculum,academic_rules,offerings,status_request,status_record,record_correction,student_document,late_registration,over_credit,slip_check,slip_approval,marks_sheet,deliberation,document_request,grade_appeal,resit_sheet"`
	Q     string `query:"q" maxLength:"100" doc:"In the subject, detail, reference or who asked"`
}

type InboxOutput struct{ Body InboxBox }

type InboxCountOutput struct {
	Body struct {
		Total   int `json:"total"`
		Overdue int `json:"overdue"`
	}
}

// ---------- operations ----------

// RegisterInbox adds the staff Inbox (A-22) to api.
func RegisterInbox(api huma.API, svc *inbox.Service, loc func(context.Context) *time.Location) {
	huma.Register(api, huma.Operation{
		OperationID: "getInbox", Method: http.MethodGet, Path: "/v1/inbox", Tags: []string{tagInbox},
		Summary: "Everything waiting on my decision, across modules (anyone signed in)",
		Description: "Each module says, as you, what you may decide now, so its own access and separation-of-duties " +
			"rules apply; what you asked for yourself is never here. Decide through the module (href). Due is the " +
			"time waiting plus a target per kind; `when` places it today in the school's time zone.",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *InboxInput) (*InboxOutput, error) {
		box, err := svc.WaitingOnMe(ctx, inbox.Filter{Group: inbox.Group(in.Group), Kind: inbox.Kind(in.Kind), Query: in.Q})
		if err != nil {
			return nil, err
		}
		now, zone := time.Now(), loc(ctx)
		out := InboxBox{Items: make([]InboxItem, 0, len(box.Items)), Total: box.Total, Overdue: box.Overdue,
			ByGroup: map[string]int{}, ByKind: map[string]int{}}
		for g, n := range box.ByGroup {
			out.ByGroup[string(g)] = n
		}
		for k, n := range box.ByKind {
			out.ByKind[string(k)] = n
		}
		for _, k := range box.Unavailable {
			out.Unavailable = append(out.Unavailable, string(k))
		}
		for _, it := range box.Items {
			out.Items = append(out.Items, InboxItem{Kind: string(it.Kind), Group: string(inbox.GroupOf(it.Kind)), ID: it.ID.String(),
				Version: it.Version, Subject: it.Subject, Detail: it.Detail, Reference: it.Reference, ScopeID: uuidStr(it.Scope),
				SemesterID: uuidStr(it.Semester), FromID: uuidStr(it.From), FromName: it.FromName, Since: it.Since, Due: it.Due(),
				When: string(inbox.WhenOf(it, now, zone)), Bulk: inbox.Bulk(it.Kind), Href: it.Href})
		}
		return &InboxOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "countInbox", Method: http.MethodGet, Path: "/v1/inbox/count", Tags: []string{tagInbox},
		Summary: "How many decisions wait on me, and how many are overdue (the rail's badge)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*InboxCountOutput, error) {
		total, overdue, err := svc.Count(ctx)
		if err != nil {
			return nil, err
		}
		out := &InboxCountOutput{}
		out.Body.Total, out.Body.Overdue = total, overdue
		return out, nil
	})
}
