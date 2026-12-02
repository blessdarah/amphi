package operationshttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/operations/helpdesk"
)

// ---------- wire types ----------

type HelpCategoryWire struct {
	ID          string `json:"id" format:"uuid"`
	NameEN      string `json:"nameEn" example:"Registration"`
	NameFR      string `json:"nameFr" example:"Inscription"`
	Office      string `json:"office" enum:"registry,bursary,faculty,department,it,facilities,student_affairs,library,other"`
	HandlerRole string `json:"handlerRole" example:"registrar" doc:"The role that answers"`
	HeadRole    string `json:"headRole" example:"registrar" doc:"Who late requests go to"`
	Scope       string `json:"scope" enum:"institution,faculty,department" doc:"The office of the whole school, or of the student's faculty or department"`
	TargetDays  int    `json:"targetDays" doc:"The response target the student sees (BR-OPS-001)"`
	ReopenDays  int    `json:"reopenDays" doc:"How long a resolved request can be reopened before it closes"`
	Gate        string `json:"gate,omitempty" enum:"registration,fees,results,transcripts,records,hall"`
	Position    int    `json:"position"`
	Active      bool   `json:"active"`
	Open        int    `json:"open,omitempty" doc:"Live requests (configuration list only)"`
	Version     int    `json:"version"`
}

type HelpCategoriesOutput struct {
	Body struct {
		Items []HelpCategoryWire `json:"items"`
	}
}

type HelpCategoryOutput struct{ Body HelpCategoryWire }

type HelpCategoryIDInput struct {
	CategoryID string `path:"categoryId" format:"uuid"`
}

type HelpCategoryBody struct {
	NameEN      string `json:"nameEn" maxLength:"80"`
	NameFR      string `json:"nameFr" maxLength:"80"`
	Office      string `json:"office" enum:"registry,bursary,faculty,department,it,facilities,student_affairs,library,other"`
	HandlerRole string `json:"handlerRole" minLength:"1"`
	HeadRole    string `json:"headRole" minLength:"1"`
	Scope       string `json:"scope" enum:"institution,faculty,department"`
	TargetDays  int    `json:"targetDays" minimum:"1" maximum:"60"`
	ReopenDays  int    `json:"reopenDays" minimum:"0" maximum:"30"`
	Gate        string `json:"gate,omitempty" enum:",registration,fees,results,transcripts,records,hall"`
	Position    int    `json:"position"`
}

type AddHelpCategoryInput struct{ Body HelpCategoryBody }

type EditHelpCategoryInput struct {
	CategoryID string `path:"categoryId" format:"uuid"`
	Body       struct {
		HelpCategoryBody
		Version int `json:"version" minimum:"1"`
	}
}

type HelpCategoryVersionInput struct {
	CategoryID string `path:"categoryId" format:"uuid"`
	Body       struct {
		Version int `json:"version" minimum:"1"`
	}
}

type HelpMessageWire struct {
	Kind      string    `json:"kind" enum:"message,note,event" doc:"note: staff only, never shown to the student"`
	FromStaff bool      `json:"fromStaff"`
	Author    string    `json:"author,omitempty"`
	Body      string    `json:"body,omitempty"`
	Event     string    `json:"event,omitempty" enum:"raised,picked_up,asked,answered,resolved,reopened,confirmed,withdrawn,reassigned,rerouted"`
	At        time.Time `json:"at"`
}

type HelpStudentWire struct {
	ID        string `json:"id" format:"uuid"`
	Name      string `json:"name"`
	Matricule string `json:"matricule"`
	Programme string `json:"programme,omitempty"`
	Level     int    `json:"level"`
}

type HelpRequestWire struct {
	ID           string            `json:"id" format:"uuid"`
	Reference    string            `json:"reference" example:"HLP-2026-000731"`
	Subject      string            `json:"subject"`
	Category     HelpCategoryWire  `json:"category"`
	Status       string            `json:"status" enum:"open,in_progress,waiting,resolved,closed,withdrawn" doc:"As it reads now: resolved closes after the reopen period"`
	Late         bool              `json:"late" doc:"Waiting on the office past its target (BR-OPS-001)"`
	TargetAt     time.Time         `json:"targetAt" doc:"Moves on by the time spent waiting on the student"`
	RaisedAt     time.Time         `json:"raisedAt"`
	ResolvedAt   *time.Time        `json:"resolvedAt,omitempty"`
	ReopensUntil *time.Time        `json:"reopensUntil,omitempty"`
	Owner        string            `json:"owner,omitempty" doc:"Who in the office has it"`
	Context      map[string]string `json:"context,omitempty" doc:"What the gate said when it sent the student here"`
	Student      *HelpStudentWire  `json:"student,omitempty"`
	Messages     []HelpMessageWire `json:"messages,omitempty"`
	Version      int               `json:"version"`
}

type HelpRequestOutput struct {
	Body struct {
		HelpRequestWire
		Rights map[string]bool `json:"rights"`
	}
}

type HelpRequestsOutput struct {
	Body struct {
		Items []HelpRequestWire `json:"items"`
	}
}

type HelpRequestIDInput struct {
	RequestID string `path:"requestId" format:"uuid"`
}

type RaiseHelpInput struct {
	Body struct {
		CategoryID string            `json:"categoryId" format:"uuid"`
		Subject    string            `json:"subject" minLength:"1" maxLength:"160"`
		Body       string            `json:"body" minLength:"1" maxLength:"4000"`
		Context    map[string]string `json:"context,omitempty" doc:"From a gate's Need help?: gate, action, reason …"`
	}
}

type HelpTextInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version int    `json:"version" minimum:"1"`
		Body    string `json:"body,omitempty" maxLength:"4000"`
	}
}

type HelpVersionInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version int `json:"version" minimum:"1"`
	}
}

type HelpAnswerInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version int    `json:"version" minimum:"1"`
		Body    string `json:"body" minLength:"1" maxLength:"4000"`
		Ask     bool   `json:"ask,omitempty" doc:"Wait on the student: the clock pauses until they answer"`
		Resolve bool   `json:"resolve,omitempty" doc:"Resolve the request with this reply"`
	}
}

type HelpReassignInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version int    `json:"version" minimum:"1"`
		OwnerID string `json:"ownerId" format:"uuid" doc:"Someone who answers the category at the request's unit"`
		Note    string `json:"note,omitempty" maxLength:"4000"`
	}
}

type HelpRerouteInput struct {
	RequestID string `path:"requestId" format:"uuid"`
	Body      struct {
		Version    int    `json:"version" minimum:"1"`
		CategoryID string `json:"categoryId" format:"uuid"`
		Note       string `json:"note,omitempty" maxLength:"4000"`
	}
}

type HelpQueueInput struct {
	View       string `query:"view" enum:"office,mine,waiting,late,resolved" default:"office"`
	CategoryID string `query:"categoryId" format:"uuid"`
}

// ---------- operations ----------

func helpOp(tag string, o huma.Operation) huma.Operation { return op("M27", tag, o) }

// RegisterHelpdesk adds the requests and helpdesk operations (M27) to api.
func RegisterHelpdesk(api huma.API, svc *helpdesk.Service) {
	// the student's side (S-25)
	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "listMyHelpCategories", Method: http.MethodGet, Path: "/v1/me/help-categories",
		Summary: "The categories you can raise a request in, with their response targets"}),
		func(ctx context.Context, _ *struct{}) (*HelpCategoriesOutput, error) {
			cs, err := svc.StudentCategories(ctx)
			if err != nil {
				return nil, err
			}
			out := &HelpCategoriesOutput{}
			out.Body.Items = make([]HelpCategoryWire, 0, len(cs))
			for _, c := range cs {
				out.Body.Items = append(out.Body.Items, toCategory(c))
			}
			return out, nil
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "listMyHelpRequests", Method: http.MethodGet, Path: "/v1/me/help-requests",
		Summary: "Your requests, newest first"}),
		func(ctx context.Context, _ *struct{}) (*HelpRequestsOutput, error) {
			rows, err := svc.Mine(ctx)
			if err != nil {
				return nil, err
			}
			out := &HelpRequestsOutput{}
			out.Body.Items = make([]HelpRequestWire, 0, len(rows))
			now := time.Now()
			for _, r := range rows {
				w := toHelpRequest(r.Request, r.Category, r.Shown, now)
				out.Body.Items = append(out.Body.Items, w)
			}
			return out, nil
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "raiseHelpRequest", Method: http.MethodPost, Path: "/v1/me/help-requests",
		DefaultStatus: http.StatusCreated, Summary: "Raise a request: routed to the category's office, with its response target (BR-OPS-001)",
		Description: "`helpdesk.too_many_live` (409): the student already has 10 requests open, in progress or waiting."}),
		func(ctx context.Context, in *RaiseHelpInput) (*HelpRequestOutput, error) {
			r, err := svc.Raise(ctx, helpdesk.RaiseInput{CategoryID: uuid.MustParse(in.Body.CategoryID), Subject: in.Body.Subject, Body: in.Body.Body,
				Context: in.Body.Context})
			return myRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "getMyHelpRequest", Method: http.MethodGet, Path: "/v1/me/help-requests/{requestId}",
		Summary: "One of your requests, with its thread"}),
		func(ctx context.Context, in *HelpRequestIDInput) (*HelpRequestOutput, error) {
			return myRequestOut(ctx, svc, uuid.MustParse(in.RequestID), nil)
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "replyToHelpRequest", Method: http.MethodPost,
		Path: "/v1/me/help-requests/{requestId}/reply", Summary: "Write on your request; an answer to the office's question puts it back with them"}),
		func(ctx context.Context, in *HelpTextInput) (*HelpRequestOutput, error) {
			r, err := svc.Reply(ctx, uuid.MustParse(in.RequestID), in.Body.Version, in.Body.Body)
			return myRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "reopenHelpRequest", Method: http.MethodPost,
		Path: "/v1/me/help-requests/{requestId}/reopen", Summary: "It isn't solved: reopen a resolved request within the reopen period",
		Description: "`helpdesk.reopen_closed` (409): the reopen period is over; raise a new request."}),
		func(ctx context.Context, in *HelpTextInput) (*HelpRequestOutput, error) {
			r, err := svc.Reopen(ctx, uuid.MustParse(in.RequestID), in.Body.Version, in.Body.Body)
			return myRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "confirmHelpRequest", Method: http.MethodPost,
		Path: "/v1/me/help-requests/{requestId}/confirm", Summary: "It's solved: close a resolved request"}),
		func(ctx context.Context, in *HelpVersionInput) (*HelpRequestOutput, error) {
			r, err := svc.Confirm(ctx, uuid.MustParse(in.RequestID), in.Body.Version)
			return myRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagMyRequests, huma.Operation{OperationID: "withdrawHelpRequest", Method: http.MethodPost,
		Path: "/v1/me/help-requests/{requestId}/withdraw", Summary: "You no longer need it: withdraw a request"}),
		func(ctx context.Context, in *HelpVersionInput) (*HelpRequestOutput, error) {
			r, err := svc.Withdraw(ctx, uuid.MustParse(in.RequestID), in.Body.Version)
			return myRequestOut(ctx, svc, r.ID, err)
		})

	// the office's side (A-36)
	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "listHelpRequests", Method: http.MethodGet, Path: "/v1/help-requests",
		Summary:     "The requests of a view you work: only the categories whose role you hold, at the student's unit",
		Description: "Live views come oldest target first; resolved newest first. late: past target, for those who answer or head the category."}),
		func(ctx context.Context, in *HelpQueueInput) (*HelpRequestsOutput, error) {
			q := helpdesk.QueueQuery{View: in.View}
			if in.CategoryID != "" {
				id := uuid.MustParse(in.CategoryID)
				q.Category = &id
			}
			rows, err := svc.Queue(ctx, q)
			if err != nil {
				return nil, err
			}
			out := &HelpRequestsOutput{}
			out.Body.Items = make([]HelpRequestWire, 0, len(rows))
			now := time.Now()
			for _, r := range rows {
				w := toHelpRequest(r.Request, r.Category, r.Shown, now)
				w.Owner, w.Student = r.Owner, toHelpStudent(r.Student)
				out.Body.Items = append(out.Body.Items, w)
			}
			return out, nil
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "getHelpRequest", Method: http.MethodGet, Path: "/v1/help-requests/{requestId}",
		Summary: "One request with its whole thread, notes too"}),
		func(ctx context.Context, in *HelpRequestIDInput) (*HelpRequestOutput, error) {
			return officeRequestOut(ctx, svc, uuid.MustParse(in.RequestID), nil)
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "pickUpHelpRequest", Method: http.MethodPost,
		Path: "/v1/help-requests/{requestId}/pick-up", Summary: "Take a request: you are its owner from now"}),
		func(ctx context.Context, in *HelpVersionInput) (*HelpRequestOutput, error) {
			r, err := svc.PickUp(ctx, uuid.MustParse(in.RequestID), in.Body.Version)
			return officeRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "answerHelpRequest", Method: http.MethodPost,
		Path: "/v1/help-requests/{requestId}/answer", Summary: "Reply to the student; ask them something, or resolve with the reply"}),
		func(ctx context.Context, in *HelpAnswerInput) (*HelpRequestOutput, error) {
			r, err := svc.Answer(ctx, uuid.MustParse(in.RequestID), in.Body.Version, helpdesk.AnswerInput{Body: in.Body.Body, Ask: in.Body.Ask,
				Resolve: in.Body.Resolve})
			return officeRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "noteHelpRequest", Method: http.MethodPost,
		Path: "/v1/help-requests/{requestId}/note", Summary: "Add a note the student doesn't see"}),
		func(ctx context.Context, in *HelpTextInput) (*HelpRequestOutput, error) {
			r, err := svc.Note(ctx, uuid.MustParse(in.RequestID), in.Body.Version, in.Body.Body)
			return officeRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "resolveHelpRequest", Method: http.MethodPost,
		Path: "/v1/help-requests/{requestId}/resolve", Summary: "Resolve without a reply (the answer was given another way)"}),
		func(ctx context.Context, in *HelpVersionInput) (*HelpRequestOutput, error) {
			r, err := svc.Resolve(ctx, uuid.MustParse(in.RequestID), in.Body.Version)
			return officeRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "reassignHelpRequest", Method: http.MethodPost,
		Path: "/v1/help-requests/{requestId}/reassign", Summary: "Give a request to someone in the office (the head of the office, US-M27-06)",
		Description: "`helpdesk.not_holder` (422): they don't answer the category at the request's unit."}),
		func(ctx context.Context, in *HelpReassignInput) (*HelpRequestOutput, error) {
			r, err := svc.Reassign(ctx, uuid.MustParse(in.RequestID), in.Body.Version, uuid.MustParse(in.Body.OwnerID), in.Body.Note)
			return officeRequestOut(ctx, svc, r.ID, err)
		})

	huma.Register(api, helpOp(tagQueue, huma.Operation{OperationID: "rerouteHelpRequest", Method: http.MethodPost,
		Path: "/v1/help-requests/{requestId}/reroute", Summary: "Send a request raised in the wrong category to another office; the student is told",
		Description: "Nobody owns it after; its target is the new category's, counted from when it was raised. You may no longer see it."}),
		func(ctx context.Context, in *HelpRerouteInput) (*HelpRequestOutput, error) {
			r, err := svc.Reroute(ctx, uuid.MustParse(in.RequestID), in.Body.Version, uuid.MustParse(in.Body.CategoryID), in.Body.Note)
			if err != nil {
				return nil, err
			}
			out := &HelpRequestOutput{}
			out.Body.HelpRequestWire = HelpRequestWire{ID: r.ID.String(), Reference: r.Reference, Subject: r.Subject, Status: string(r.Status),
				TargetAt: r.TargetAt, RaisedAt: r.RaisedAt, Version: r.Version}
			out.Body.Rights = map[string]bool{}
			return out, nil
		})

	// categories (the system administrator)
	huma.Register(api, helpOp(tagCategories, huma.Operation{OperationID: "listHelpCategories", Method: http.MethodGet, Path: "/v1/help-categories",
		Summary: "Every request category, active first, with its live requests"}),
		func(ctx context.Context, _ *struct{}) (*HelpCategoriesOutput, error) {
			rows, err := svc.Categories(ctx)
			if err != nil {
				return nil, err
			}
			out := &HelpCategoriesOutput{}
			out.Body.Items = make([]HelpCategoryWire, 0, len(rows))
			for _, r := range rows {
				w := toCategory(r.Category)
				w.Open = r.Open
				out.Body.Items = append(out.Body.Items, w)
			}
			return out, nil
		})

	huma.Register(api, helpOp(tagCategories, huma.Operation{OperationID: "addHelpCategory", Method: http.MethodPost, Path: "/v1/help-categories",
		DefaultStatus: http.StatusCreated, Summary: "Add a category",
		Description: "`helpdesk.unknown_role` (422): a role not in the roles catalogue. `helpdesk.gate_taken` (409): another active category opens from that gate."}),
		func(ctx context.Context, in *AddHelpCategoryInput) (*HelpCategoryOutput, error) {
			c, err := svc.AddCategory(ctx, categoryInput(in.Body))
			return categoryOut(c, err)
		})

	huma.Register(api, helpOp(tagCategories, huma.Operation{OperationID: "getHelpCategory", Method: http.MethodGet, Path: "/v1/help-categories/{categoryId}",
		Summary: "One category"}),
		func(ctx context.Context, in *HelpCategoryIDInput) (*HelpCategoryOutput, error) {
			c, err := svc.Category(ctx, uuid.MustParse(in.CategoryID))
			return categoryOut(c, err)
		})

	huma.Register(api, helpOp(tagCategories, huma.Operation{OperationID: "editHelpCategory", Method: http.MethodPatch, Path: "/v1/help-categories/{categoryId}",
		Summary: "Change a category; requests already raised keep their target"}),
		func(ctx context.Context, in *EditHelpCategoryInput) (*HelpCategoryOutput, error) {
			c, err := svc.EditCategory(ctx, uuid.MustParse(in.CategoryID), in.Body.Version, categoryInput(in.Body.HelpCategoryBody))
			return categoryOut(c, err)
		})

	huma.Register(api, helpOp(tagCategories, huma.Operation{OperationID: "archiveHelpCategory", Method: http.MethodPost,
		Path: "/v1/help-categories/{categoryId}/archive", Summary: "Stop students choosing a category; its requests carry on"}),
		func(ctx context.Context, in *HelpCategoryVersionInput) (*HelpCategoryOutput, error) {
			c, err := svc.ArchiveCategory(ctx, uuid.MustParse(in.CategoryID), in.Body.Version)
			return categoryOut(c, err)
		})

	huma.Register(api, helpOp(tagCategories, huma.Operation{OperationID: "restoreHelpCategory", Method: http.MethodPost,
		Path: "/v1/help-categories/{categoryId}/restore", Summary: "Offer a category again"}),
		func(ctx context.Context, in *HelpCategoryVersionInput) (*HelpCategoryOutput, error) {
			c, err := svc.RestoreCategory(ctx, uuid.MustParse(in.CategoryID), in.Body.Version)
			return categoryOut(c, err)
		})
}

func toCategory(c helpdesk.Category) HelpCategoryWire {
	return HelpCategoryWire{ID: c.ID.String(), NameEN: c.NameEN, NameFR: c.NameFR, Office: string(c.Office), HandlerRole: c.HandlerRole,
		HeadRole: c.HeadRole, Scope: string(c.Scope), TargetDays: c.TargetDays, ReopenDays: c.ReopenDays, Gate: c.Gate, Position: c.Position,
		Active: c.Active, Version: c.Version}
}

func categoryInput(b HelpCategoryBody) helpdesk.CategoryInput {
	return helpdesk.CategoryInput{NameEN: b.NameEN, NameFR: b.NameFR, Office: helpdesk.Office(b.Office), HandlerRole: b.HandlerRole,
		HeadRole: b.HeadRole, Scope: helpdesk.Scope(b.Scope), TargetDays: b.TargetDays, ReopenDays: b.ReopenDays, Gate: b.Gate, Position: b.Position}
}

func categoryOut(c helpdesk.Category, err error) (*HelpCategoryOutput, error) {
	if err != nil {
		return nil, err
	}
	return &HelpCategoryOutput{Body: toCategory(c)}, nil
}

func toHelpRequest(r helpdesk.Request, c helpdesk.Category, shown helpdesk.Status, now time.Time) HelpRequestWire {
	return HelpRequestWire{ID: r.ID.String(), Reference: r.Reference, Subject: r.Subject, Category: toCategory(c), Status: string(shown),
		Late: r.Late(now), TargetAt: r.TargetAt, RaisedAt: r.RaisedAt, ResolvedAt: r.ResolvedAt, ReopensUntil: r.ReopensUntil(c),
		Context: r.Context, Version: r.Version}
}

func toHelpStudent(s helpdesk.Student) *HelpStudentWire {
	if s.ID == uuid.Nil {
		return nil
	}
	return &HelpStudentWire{ID: s.ID.String(), Name: s.Name, Matricule: s.Matricule, Programme: s.Programme, Level: s.Level}
}

func toMessages(ms []helpdesk.Message, names map[uuid.UUID]string) []HelpMessageWire {
	out := make([]HelpMessageWire, 0, len(ms))
	for _, m := range ms {
		w := HelpMessageWire{Kind: string(m.Kind), FromStaff: m.FromStaff, Body: m.Body, Event: m.Event, At: m.At}
		if m.AuthorID != nil {
			w.Author = names[*m.AuthorID]
		}
		out = append(out, w)
	}
	return out
}

func myRequestOut(ctx context.Context, svc *helpdesk.Service, id uuid.UUID, err error) (*HelpRequestOutput, error) {
	if err != nil {
		return nil, err
	}
	v, err := svc.MyRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &HelpRequestOutput{}
	out.Body.HelpRequestWire = toHelpRequest(v.Request, v.Category, v.Shown, time.Now())
	out.Body.Messages = toMessages(v.Messages, v.Names)
	if v.OwnerID != nil {
		out.Body.Owner = v.Names[*v.OwnerID]
	}
	out.Body.Rights = map[string]bool{"reply": v.Rights.Reply, "reopen": v.Rights.Reopen, "confirm": v.Rights.Confirm, "withdraw": v.Rights.Withdraw}
	return out, nil
}

func officeRequestOut(ctx context.Context, svc *helpdesk.Service, id uuid.UUID, err error) (*HelpRequestOutput, error) {
	if err != nil {
		return nil, err
	}
	v, err := svc.Request(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &HelpRequestOutput{}
	out.Body.HelpRequestWire = toHelpRequest(v.Request, v.Category, v.Shown, time.Now())
	out.Body.Owner, out.Body.Student = v.Owner, toHelpStudent(v.Student)
	out.Body.Messages = toMessages(v.Messages, v.Names)
	out.Body.Rights = map[string]bool{"pickUp": v.Rights.PickUp, "answer": v.Rights.Answer, "note": v.Rights.Note, "resolve": v.Rights.Resolve,
		"reassign": v.Rights.Reassign, "reroute": v.Rights.Reroute}
	return out, nil
}
