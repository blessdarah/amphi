package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/operations/helpdesk"
	"unisys/web"
	c "unisys/web/components"
)

// Requests (M27, A-36, Paper "University System · Admin" Phase 8): an office's queue of the
// requests students raise (only the categories whose role the caller holds, at the student's
// faculty or department), one request's thread with the reply box (reply, ask the student and
// pause the clock, resolve, internal note), pick up, reassign (the head of the office, for late
// ones) and reroute to another category; the categories with their targets.

const requestsPath = "/admin/requests"

// requestsHref is where Requests opens for the caller, or "" when nothing in it is theirs.
// on: the school has switched M27 on.
func (h *handlers) requestsHref(ctx context.Context, on bool) string {
	if h.d.Helpdesk == nil || !on {
		return ""
	}
	switch {
	case h.d.Helpdesk.CanHandle(ctx):
		return requestsPath
	case h.d.Helpdesk.CanConfigure(ctx):
		return requestsPath + "/categories"
	}
	return ""
}

func (h *handlers) requestsOff(w http.ResponseWriter, r *http.Request) bool {
	if h.d.Helpdesk == nil || !h.moduleOn(r.Context(), "M27") {
		web.NotFound(w, r)
		return true
	}
	return false
}

// requestsPanel is Requests' context panel (P8: the queue's views, then the categories).
func (h *handlers) requestsPanel(r *http.Request, v web.View, p *c.ShellProps, item func(key, label string, icon c.IconName, href, count string) c.NavItem) {
	ctx := r.Context()
	p.Title, p.Tag, p.Footnote = v.T("web.req.title"), "", v.T("web.req.panel_note")
	if h.d.Helpdesk.CanHandle(ctx) {
		counts, _ := h.d.Helpdesk.QueueCounts(ctx)
		g := c.NavGroup{Label: v.T("web.req.group.queue")}
		icons := map[string]c.IconName{helpdesk.ViewOffice: c.IconInbox, helpdesk.ViewMine: c.IconStudents, helpdesk.ViewWaiting: c.IconClock,
			helpdesk.ViewLate: c.IconAlertCircle, helpdesk.ViewResolved: c.IconCheck}
		for _, view := range helpdesk.Views {
			g.Items = append(g.Items, item("view-"+view, v.T("web.req.view."+view), icons[view], requestsPath+"?view="+view, panelCount(counts[view])))
		}
		p.Groups = append(p.Groups, g)
	}
	if h.d.Helpdesk.CanConfigure(ctx) {
		p.Groups = append(p.Groups, c.NavGroup{Label: v.T("web.req.group.settings"), Items: []c.NavItem{
			item("categories", v.T("web.req.categories"), c.IconSetup, requestsPath+"/categories", "")}})
	}
}

// ---------- the queue (P8-01) ----------

type helpQueuePage struct {
	View       string
	Rows       []helpdesk.Row
	Tabs       []c.Tab
	Table      web.Table
	Filters    c.FilterBarProps
	Pager      c.PagerProps
	Offices    []helpdesk.Office
	Categories []helpdesk.Category
	Flash      string
	Now        time.Time
}

func (h *handlers) helpQueue(w http.ResponseWriter, r *http.Request) {
	if h.requestsOff(w, r) {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.req.title")
	if !h.d.Helpdesk.CanHandle(ctx) {
		if to := h.requestsHref(ctx, true); to != "" {
			redirect(w, r, to)
			return
		}
		noAccess(w, r)
		return
	}
	p := helpQueuePage{Table: web.TableOf(r.URL), Now: time.Now()}
	if r.URL.Query().Get("done") == "rerouted_away" {
		p.Flash = v.T("web.req.flash.rerouted_away")
	}
	p.View = p.Table.Get("view")
	if !slices.Contains(helpdesk.Views, p.View) {
		p.View = helpdesk.ViewOffice
	}
	counts, err := h.d.Helpdesk.QueueCounts(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	for _, view := range helpdesk.Views {
		t := c.Tab{Label: v.T("web.req.view." + view), Href: requestsPath + "?view=" + view, Active: p.View == view}
		if n, ok := counts[view]; ok {
			t.Count = strconv.Itoa(n)
			if view == helpdesk.ViewLate && n > 0 {
				t.Tone = c.Danger
			}
		}
		p.Tabs = append(p.Tabs, t)
	}
	q := helpdesk.QueueQuery{View: p.View}
	if id, err := uuid.Parse(p.Table.Get("category")); err == nil {
		q.Category = &id
	}
	rows, err := h.d.Helpdesk.Queue(ctx, helpdesk.QueueQuery{View: p.View})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if p.Offices, err = h.d.Helpdesk.MyOffices(ctx); err != nil {
		h.problem(w, r, err)
		return
	}
	cats, seen := map[uuid.UUID]int{}, map[uuid.UUID]helpdesk.Category{}
	search := strings.ToLower(p.Table.Get("q"))
	var shown []helpdesk.Row
	for _, row := range rows {
		cats[row.CategoryID]++
		seen[row.CategoryID] = row.Category
		if q.Category != nil && row.CategoryID != *q.Category {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(row.Reference+" "+row.Subject+" "+row.Student.Name+" "+row.Student.Matricule), search) {
			continue
		}
		shown = append(shown, row)
	}
	cf := web.Filter{Key: "category", Label: v.T("web.req.col.category")}
	for id, n := range cats {
		cf.Options = append(cf.Options, web.FilterValue{Value: id.String(), Label: categoryName(v, seen[id]), Count: n})
	}
	slices.SortFunc(cf.Options, func(a, b web.FilterValue) int { return strings.Compare(a.Label, b.Label) })
	match := v.T("web.req.match")
	if len(shown) == 1 {
		match = v.T("web.req.match_one")
	}
	p.Filters = p.Table.Filters(v, match, len(shown), cf)
	p.Rows = web.Slice(&p.Table, shown)
	p.Pager = p.Table.Pager(v, len(shown), len(p.Rows))
	web.Render(w, r, http.StatusOK, v, helpQueueView(v, h.shell(r, v, "requests", "view-"+p.View), p))
}

// ---------- one request (P8-02, P8-03) ----------

type requestPageAdmin struct {
	R      helpdesk.View
	Dialog string // reassign, reroute
	Body   string
	Err    string
	Flash  string
	Alert  string
	Now    time.Time
}

func helpHref(id uuid.UUID, extra string) string { return requestsPath + "/" + id.String() + extra }

func (h *handlers) helpRequest(w http.ResponseWriter, r *http.Request) {
	h.renderHelpRequest(w, r, http.StatusOK, requestPageAdmin{})
}

func (h *handlers) renderHelpRequest(w http.ResponseWriter, r *http.Request, status int, p requestPageAdmin) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.requestsOff(w, r) {
		return
	}
	v := web.NewView(r, "web.req.title")
	rv, err := h.d.Helpdesk.Request(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.R, p.Now = rv, time.Now()
	q := r.URL.Query()
	if p.Dialog == "" && p.Alert == "" {
		switch dl := q.Get("dialog"); {
		case dl == "reassign" && rv.Rights.Reassign, dl == "reroute" && rv.Rights.Reroute:
			p.Dialog = dl
		}
	}
	if d := q.Get("done"); d != "" {
		p.Flash = v.T("web.req.flash." + d)
	}
	web.Render(w, r, status, v, helpRequestView(v, h.shell(r, v, "requests", "view-"+helpdesk.ViewOffice), p))
}

// answerRequest is the reply box: send, send and ask (the clock pauses), send and resolve.
func (h *handlers) answerRequest(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.requestsOff(w, r) {
		return
	}
	body := strings.TrimSpace(r.PostFormValue("body"))
	do := r.PostFormValue("do")
	_, err = h.d.Helpdesk.Answer(r.Context(), id, formVersion(r), helpdesk.AnswerInput{Body: body, Ask: do == "ask", Resolve: do == "resolve"})
	done := "answered"
	switch do {
	case "ask":
		done = "asked"
	case "resolve":
		done = "resolved"
	}
	h.afterHelp(w, r, id, err, done, body)
}

func (h *handlers) noteRequest(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if h.requestsOff(w, r) {
		return
	}
	body := strings.TrimSpace(r.PostFormValue("body"))
	_, err = h.d.Helpdesk.Note(r.Context(), id, formVersion(r), body)
	h.afterHelp(w, r, id, err, "noted", body)
}

// requestStep runs pick up, resolve, reassign and reroute.
func (h *handlers) requestStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			web.NotFound(w, r)
			return
		}
		if h.requestsOff(w, r) {
			return
		}
		ctx := r.Context()
		version := formVersion(r)
		note := strings.TrimSpace(r.PostFormValue("note"))
		v := web.NewView(r, "web.req.title")
		switch step {
		case "pick-up":
			_, err = h.d.Helpdesk.PickUp(ctx, id, version)
		case "resolve":
			_, err = h.d.Helpdesk.Resolve(ctx, id, version)
		case "reassign", "reroute":
			to, perr := uuid.Parse(r.PostFormValue("to"))
			if perr != nil {
				w.Header().Set("HX-Replace-Url", helpHref(id, "?dialog="+step))
				h.renderHelpRequest(w, r, http.StatusUnprocessableEntity, requestPageAdmin{Dialog: step, Err: v.T("web.req.choose_first"), Body: note})
				return
			}
			if step == "reassign" {
				_, err = h.d.Helpdesk.Reassign(ctx, id, version, to, note)
			} else {
				_, err = h.d.Helpdesk.Reroute(ctx, id, version, to, note)
				// Sent to an office the caller doesn't work: back to their queue, not a 404.
				if _, gone := h.d.Helpdesk.Request(ctx, id); err == nil && gone != nil {
					redirect(w, r, requestsPath+"?done=rerouted_away")
					return
				}
			}
		}
		h.afterHelp(w, r, id, err, strings.ReplaceAll(step, "-", "_"), "")
	}
}

func (h *handlers) afterHelp(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error, done, body string) {
	if err == nil {
		redirect(w, r, helpHref(id, "?done="+done))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.req.title")
	w.Header().Set("HX-Replace-Url", helpHref(id, ""))
	h.renderHelpRequest(w, r, http.StatusUnprocessableEntity, requestPageAdmin{Alert: message(v.Locale, err), Body: body})
}

// ---------- categories (P8-04) ----------

type categoriesPage struct {
	Rows  []helpdesk.CategoryRow
	Form  *categoryForm
	Roles []helpdesk.RoleOption
	Flash string
	Alert string
}

type categoryForm struct {
	ID                    string
	Version               int
	NameEN, NameFR        string
	Office                string
	Handler, Head         string
	Scope                 string
	Target, Reopen, Order string
	Gate                  string
	Errs                  map[string]string
	Alert                 string
}

func (h *handlers) categories(w http.ResponseWriter, r *http.Request) {
	h.renderCategories(w, r, http.StatusOK, nil)
}

func (h *handlers) renderCategories(w http.ResponseWriter, r *http.Request, status int, form *categoryForm) {
	if h.requestsOff(w, r) {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.req.categories")
	if !h.d.Helpdesk.CanConfigure(ctx) {
		noAccess(w, r)
		return
	}
	rows, err := h.d.Helpdesk.Categories(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := categoriesPage{Rows: rows, Roles: h.d.Helpdesk.RoleOptions(), Form: form}
	q := r.URL.Query()
	if p.Form == nil {
		if q.Get("new") == "1" {
			p.Form = &categoryForm{Office: string(helpdesk.OfficeRegistry), Scope: string(helpdesk.ScopeInstitution), Target: "3", Reopen: "7",
				Order: strconv.Itoa(len(rows) + 1), Errs: map[string]string{}}
		} else if id, err := uuid.Parse(q.Get("edit")); err == nil {
			for _, row := range rows {
				if row.ID == id {
					p.Form = formOfCategory(row.Category)
				}
			}
		}
	}
	if d := q.Get("done"); d != "" {
		p.Flash = v.T("web.req.flash." + d)
	}
	web.Render(w, r, status, v, categoriesView(v, h.shell(r, v, "requests", "categories"), p))
}

func formOfCategory(cat helpdesk.Category) *categoryForm {
	return &categoryForm{ID: cat.ID.String(), Version: cat.Version, NameEN: cat.NameEN, NameFR: cat.NameFR, Office: string(cat.Office),
		Handler: cat.HandlerRole, Head: cat.HeadRole, Scope: string(cat.Scope), Target: strconv.Itoa(cat.TargetDays),
		Reopen: strconv.Itoa(cat.ReopenDays), Order: strconv.Itoa(cat.Position), Gate: cat.Gate, Errs: map[string]string{}}
}

func (h *handlers) saveCategory(w http.ResponseWriter, r *http.Request) {
	if h.requestsOff(w, r) {
		return
	}
	_ = r.ParseForm()
	pf := r.PostForm
	f := &categoryForm{ID: pf.Get("id"), NameEN: strings.TrimSpace(pf.Get("name_en")), NameFR: strings.TrimSpace(pf.Get("name_fr")),
		Office: pf.Get("office"), Handler: pf.Get("handler"), Head: pf.Get("head"), Scope: pf.Get("scope"), Target: strings.TrimSpace(pf.Get("target")),
		Reopen: strings.TrimSpace(pf.Get("reopen")), Order: strings.TrimSpace(pf.Get("order")), Gate: pf.Get("gate"), Errs: map[string]string{}}
	f.Version, _ = strconv.Atoi(pf.Get("version"))
	in := helpdesk.CategoryInput{NameEN: f.NameEN, NameFR: f.NameFR, Office: helpdesk.Office(f.Office), HandlerRole: f.Handler, HeadRole: f.Head,
		Scope: helpdesk.Scope(f.Scope), Gate: f.Gate}
	in.TargetDays, _ = strconv.Atoi(f.Target)
	in.ReopenDays, _ = strconv.Atoi(f.Reopen)
	in.Position, _ = strconv.Atoi(f.Order)
	ctx := r.Context()
	var err error
	if id, perr := uuid.Parse(f.ID); perr == nil {
		_, err = h.d.Helpdesk.EditCategory(ctx, id, f.Version, in)
	} else {
		_, err = h.d.Helpdesk.AddCategory(ctx, in)
	}
	if err == nil {
		done := "category_added"
		if f.ID != "" {
			done = "category_saved"
		}
		redirect(w, r, requestsPath+"/categories?done="+done)
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.req.categories")
	if fe := fieldErrors(v.Locale, err); fe != nil {
		for k, m := range fe {
			f.Errs[strings.ToLower(k)] = m
		}
	} else {
		f.Alert = message(v.Locale, err)
	}
	back := requestsPath + "/categories?new=1"
	if f.ID != "" {
		back = requestsPath + "/categories?edit=" + f.ID
	}
	w.Header().Set("HX-Replace-Url", back)
	h.renderCategories(w, r, http.StatusUnprocessableEntity, f)
}

func (h *handlers) categoryStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			web.NotFound(w, r)
			return
		}
		if h.requestsOff(w, r) {
			return
		}
		if step == "archive" {
			_, err = h.d.Helpdesk.ArchiveCategory(r.Context(), id, formVersion(r))
		} else {
			_, err = h.d.Helpdesk.RestoreCategory(r.Context(), id, formVersion(r))
		}
		if err != nil {
			h.problem(w, r, err)
			return
		}
		redirect(w, r, requestsPath+"/categories?done=category_"+step+"d")
	}
}

// ---------- words the templates share ----------

func categoryName(v web.View, cat helpdesk.Category) string { return cat.Name(v.Locale) }

func helpStatus(v web.View, st helpdesk.Status, late bool) (string, c.Tone) {
	label := v.T("web.req.status." + string(st))
	switch {
	case late:
		return label + " · " + v.T("web.req.late"), c.Danger
	case st == helpdesk.StatusOpen:
		return label, c.Warning
	case st == helpdesk.StatusInProgress:
		return label, c.Info
	case st == helpdesk.StatusWaiting:
		return label, c.Neutral
	case st == helpdesk.StatusResolved:
		return label, c.Success
	}
	return label, c.Neutral
}

// targetText: "due in 2 days", "due today", "3 days late", "paused" while waiting.
func targetText(v web.View, r helpdesk.Row, now time.Time) string {
	switch r.Shown {
	case helpdesk.StatusWaiting:
		return v.T("web.req.target.paused")
	case helpdesk.StatusResolved, helpdesk.StatusClosed, helpdesk.StatusWithdrawn:
		return dateOf(v, &r.TargetAt)
	}
	days := int(r.TargetAt.Sub(now).Hours() / 24)
	switch {
	case r.Late:
		return counted(v, "web.req.target.late", max(1, -days))
	case days < 1:
		return v.T("web.req.target.today")
	}
	return counted(v, "web.req.target.in", days)
}

// messageAuthor names who wrote a message.
func messageAuthor(v web.View, m helpdesk.Message, names map[uuid.UUID]string) string {
	if m.AuthorID != nil {
		if n := names[*m.AuthorID]; n != "" {
			return n
		}
	}
	if m.FromStaff {
		return v.T("web.req.the_office")
	}
	return v.T("web.req.the_student")
}

func scopeOptions(v web.View) []c.Option {
	var out []c.Option
	for _, s := range []helpdesk.Scope{helpdesk.ScopeInstitution, helpdesk.ScopeFaculty, helpdesk.ScopeDepartment} {
		out = append(out, c.Option{Value: string(s), Label: v.T("web.req.scope." + string(s))})
	}
	return out
}

func officeOptions(v web.View) []c.Option {
	var out []c.Option
	for _, o := range helpdesk.Offices {
		out = append(out, c.Option{Value: string(o), Label: v.T("web.req.office." + string(o))})
	}
	return out
}

func helpRoleOptions(v web.View, roles []helpdesk.RoleOption) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.req.choose_role")}}
	for _, ro := range roles {
		out = append(out, c.Option{Value: ro.Key, Label: v.T("role.name." + ro.Key)})
	}
	return out
}

func gateOptions(v web.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.req.no_gate")}}
	for _, g := range helpdesk.Gates {
		out = append(out, c.Option{Value: g, Label: v.T("web.req.gate." + g)})
	}
	return out
}

func officesText(v web.View, os []helpdesk.Office) string {
	var out []string
	for _, o := range os {
		out = append(out, v.T("web.req.office."+string(o)))
	}
	return strings.Join(out, " · ")
}

// eventText is an event line of the thread: "Amina Fon picked it up", "Rerouted to Letters".
func eventText(v web.View, m helpdesk.Message, names map[uuid.UUID]string) string {
	name := v.T("web.req.the_office")
	if m.AuthorID != nil && names[*m.AuthorID] != "" {
		name = names[*m.AuthorID]
	}
	return strconvReplace(v.T("web.req.event."+m.Event), "{name}", name, "{to}", m.Body)
}

// dateTimeOf: "2 Dec · 09:40" in the school's zone.
func dateTimeOf(v web.View, t time.Time) string {
	return shortDate(v, t) + " · " + t.Format("15:04")
}

// lateBody says how late a request is and who may reassign it (BR-OPS-001).
func lateBody(v web.View, r helpdesk.View) string {
	if r.Rights.Reassign {
		return v.T("web.req.late_body_head")
	}
	return strconvReplace(v.T("web.req.late_body"), "{role}", v.T("role.name."+r.Category.HeadRole))
}

func rerouteOptions(v web.View, r helpdesk.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.req.choose_category")}}
	for _, cat := range r.Categories {
		if cat.ID != r.CategoryID {
			out = append(out, c.Option{Value: cat.ID.String(), Label: categoryName(v, cat) + " · " + v.T("web.req.office."+string(cat.Office))})
		}
	}
	return out
}
