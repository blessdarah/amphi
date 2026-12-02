package student

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/operations/helpdesk"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Help (M27, S-25): the student's requests to an office. /help lists them; /help/new raises
// one in a category (a gate's "Need help?" links to /help/new?gate=registration&reason=…, which
// picks the category tied to that gate and carries what blocked the student); /help/{id} is the
// thread, with the reply box while the office waits on the student, and reopen, confirm or
// withdraw as the request allows. Everything comes from helpdesk.Service, as /v1/me/help-*.

// helpOn: the school runs Requests & helpdesk (M27) and the student may raise requests.
func (h *handlers) helpOn(ctx context.Context) bool {
	if h.d.Helpdesk == nil {
		return false
	}
	m, err := h.d.Me.Get(ctx)
	return err == nil && slices.Contains(m.Modules, "M27") && h.d.Helpdesk.CanRaise(ctx)
}

type helpListPage struct {
	Frame homePage
	Live  []helpdesk.StudentRow
	Done  []helpdesk.StudentRow
	Sent  string
	Loc   *time.Location // the school's time zone
}

func (h *handlers) helpList(w http.ResponseWriter, r *http.Request) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	if !h.helpOn(r.Context()) {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.student.help.title")
	rows, err := h.d.Helpdesk.Mine(r.Context())
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	p := helpListPage{Frame: fp, Sent: r.URL.Query().Get("sent"), Loc: dash.Now(r.Context(), h.d.Clock).Location()}
	for _, row := range rows {
		switch row.Shown {
		case helpdesk.StatusClosed, helpdesk.StatusWithdrawn:
			p.Done = append(p.Done, row)
		default:
			p.Live = append(p.Live, row)
		}
	}
	web.Render(w, r, http.StatusOK, v, helpListView(v, p))
}

type helpFormPage struct {
	Frame      homePage
	Categories []helpdesk.Category
	Category   string
	Subject    string
	Body       string
	Context    map[string]string // from a gate: carried as hidden fields
	Errs       map[string]string
}

// helpContextKeys are what a gate's link may carry into a request.
var helpContextKeys = []string{"gate", "action", "reason"}

func (h *handlers) helpForm(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := helpFormPage{Category: q.Get("category"), Context: map[string]string{}, Errs: map[string]string{}}
	for _, k := range helpContextKeys {
		if val := strings.TrimSpace(q.Get(k)); val != "" && len(val) <= 120 {
			p.Context[k] = val
		}
	}
	h.renderHelpForm(w, r, http.StatusOK, p)
}

func (h *handlers) renderHelpForm(w http.ResponseWriter, r *http.Request, status int, p helpFormPage) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	if !h.helpOn(r.Context()) {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.student.help.new")
	p.Frame = fp
	cats, err := h.d.Helpdesk.StudentCategories(ctx)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	p.Categories = cats
	if p.Category == "" && p.Context["gate"] != "" {
		if cat, err := h.d.Helpdesk.CategoryForGate(ctx, p.Context["gate"]); err == nil && cat != nil {
			p.Category = cat.ID.String()
		}
	}
	web.Render(w, r, status, v, helpFormView(v, p))
}

func (h *handlers) raiseHelp(w http.ResponseWriter, r *http.Request) {
	if !h.helpOn(r.Context()) {
		web.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	pf := r.PostForm
	p := helpFormPage{Category: pf.Get("category"), Subject: strings.TrimSpace(pf.Get("subject")), Body: strings.TrimSpace(pf.Get("body")),
		Context: map[string]string{}, Errs: map[string]string{}}
	for _, k := range helpContextKeys {
		if val := strings.TrimSpace(pf.Get("ctx_" + k)); val != "" {
			p.Context[k] = val
		}
	}
	v := web.NewView(r, "web.student.help.new")
	cat, err := uuid.Parse(p.Category)
	if err != nil {
		p.Errs["category"] = v.T("web.student.help.choose")
		h.renderHelpForm(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	req, err := h.d.Helpdesk.Raise(r.Context(), helpdesk.RaiseInput{CategoryID: cat, Subject: p.Subject, Body: p.Body, Context: p.Context})
	if err == nil {
		redirect(w, r, "/help/"+req.ID.String()+"?sent=raised")
		return
	}
	if f := fieldOf(err); f != "" {
		p.Errs[strings.ToLower(f)] = message(v.Locale, err)
	} else {
		p.Errs["form"] = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", "/help/new")
	h.renderHelpForm(w, r, http.StatusUnprocessableEntity, p)
}

type helpPage struct {
	Frame homePage
	R     helpdesk.StudentView
	Sent  string
	Error string
	Body  string
	Now   time.Time
	Loc   *time.Location
}

func (h *handlers) helpRequest(w http.ResponseWriter, r *http.Request) {
	h.renderHelp(w, r, http.StatusOK, helpPage{Sent: r.URL.Query().Get("sent")})
}

func (h *handlers) renderHelp(w http.ResponseWriter, r *http.Request, status int, p helpPage) {
	fp, ok := h.frame(w, r, sectionRequests)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || !h.helpOn(r.Context()) {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.student.help.title")
	rv, err := h.d.Helpdesk.MyRequest(ctx, id)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	now := dash.Now(ctx, h.d.Clock)
	p.Frame, p.R, p.Now, p.Loc = fp, rv, now, now.Location()
	web.Render(w, r, status, v, helpView(v, p))
}

// helpStep runs reply, reopen, confirm and withdraw.
func (h *handlers) helpStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || !h.helpOn(r.Context()) {
			web.NotFound(w, r)
			return
		}
		ctx := r.Context()
		version := formVersion(r)
		body := strings.TrimSpace(r.PostFormValue("body"))
		switch step {
		case "reply":
			_, err = h.d.Helpdesk.Reply(ctx, id, version, body)
		case "reopen":
			_, err = h.d.Helpdesk.Reopen(ctx, id, version, body)
		case "confirm":
			_, err = h.d.Helpdesk.Confirm(ctx, id, version)
		default:
			_, err = h.d.Helpdesk.Withdraw(ctx, id, version)
		}
		if err == nil {
			redirect(w, r, "/help/"+id.String()+"?sent="+step)
			return
		}
		v := web.NewView(r, "web.student.help.title")
		w.Header().Set("HX-Replace-Url", "/help/"+id.String())
		h.renderHelp(w, r, http.StatusUnprocessableEntity, helpPage{Error: message(v.Locale, err), Body: body})
	}
}

// ---------- words the templates share ----------

func helpStatus(v web.View, st helpdesk.Status) (string, c.Tone) {
	label := v.T("web.student.help.status." + string(st))
	switch st {
	case helpdesk.StatusOpen, helpdesk.StatusInProgress:
		return label, c.Info
	case helpdesk.StatusWaiting:
		return label, c.Warning
	case helpdesk.StatusResolved:
		return label, c.Success
	}
	return label, c.Neutral
}

// helpWhen: "Raised Tue 1 Dec · answer by Fri 4 Dec".
func helpWhen(v web.View, row helpdesk.StudentRow, loc *time.Location) string {
	s := strings.ReplaceAll(v.T("web.student.help.raised_on"), "{date}", dash.ShortDate(v, row.RaisedAt.In(loc)))
	if row.Shown == helpdesk.StatusOpen || row.Shown == helpdesk.StatusInProgress {
		s += " · " + strings.ReplaceAll(v.T("web.student.help.answer_by"), "{date}", dash.ShortDate(v, row.TargetAt.In(loc)))
	}
	return s
}

func helpAuthor(v web.View, m helpdesk.Message, names map[uuid.UUID]string) string {
	if !m.FromStaff {
		return v.T("web.student.help.you")
	}
	if m.AuthorID != nil && names[*m.AuthorID] != "" {
		return names[*m.AuthorID]
	}
	return v.T("web.student.help.the_office")
}

func helpEvent(v web.View, m helpdesk.Message, names map[uuid.UUID]string) string {
	return strings.NewReplacer("{name}", helpAuthor(v, m, names), "{to}", m.Body).Replace(v.T("web.student.help.event." + m.Event))
}

func helpCategoryOptions(v web.View, cats []helpdesk.Category) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.student.help.choose")}}
	for _, cat := range cats {
		out = append(out, c.Option{Value: cat.ID.String(), Label: cat.Name(v.Locale) + " · " + countText(v, "web.student.help.target_days", cat.TargetDays)})
	}
	return out
}
