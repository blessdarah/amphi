package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/web"
	c "unisys/web/components"
)

// Communications → Announcements (US-M28-06, 08; Paper A-24): compose to an audience inside the
// sender's scope (the Registrar, VC and Director of Student Affairs reach everyone, a Dean their
// faculty, a HOD their department or its programmes), my sent announcements with reach and
// reads, and retract one sent in error. The audiences offered are exactly those Announce accepts.

// announcementsPage is my sent announcements (Paper "09 Tables"): tabs by status, search, filters
// by audience and priority, and the pager. One sender's list is bounded (SentByMe), so it is
// loaded whole and paged here.
type announcementsPage struct {
	Sent       []notification.Sent // this page
	Total      int                 // sent, before any filter
	Labels     map[string]string   // audience key → its name
	Notice     string
	Retract    *notification.Sent
	Alert      string
	T          web.Table
	Tabs       []c.Tab
	Search     c.SearchProps
	FilterBar  c.FilterBarProps
	Pager      c.PagerProps
	Filtered   bool
	CanRetract map[uuid.UUID]bool // published ones the caller may still send to, so may retract
	Bulk       *c.BulkProps       // retract the ticked ones; nil: no tick boxes
	Report     *c.BulkReportProps // what the last bulk retract did
}

type composeForm struct {
	Audience string // institution, or type:id
	Level    string
	TitleEN  string
	BodyEN   string
	TitleFR  string
	BodyFR   string
	Critical bool
	Errs     map[string]string
	Alert    string
}

type composePage struct {
	Options []c.Option
	Levels  []c.Option
	Form    *composeForm
}

// ---------- sent ----------

func (h *handlers) announcements(w http.ResponseWriter, r *http.Request) {
	h.renderAnnouncements(w, r, http.StatusOK, "")
}

func (h *handlers) renderAnnouncements(w http.ResponseWriter, r *http.Request, status int, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.announcements.title")
	q := r.URL.Query()
	sent, err := h.d.Notifications.SentByMe(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := announcementsPage{Total: len(sent), Labels: h.audienceLabels(ctx, v), Notice: noticeText(v, "announcements", q.Get("done"), "1"), Alert: alert,
		CanRetract: map[uuid.UUID]bool{}, Report: web.BulkReportOf(r)}
	for i := range sent {
		if sent[i].ID.String() == q.Get("retract") && sent[i].Status == notification.AnnouncementPublished {
			p.Retract = &sent[i]
		}
		if sent[i].Status == notification.AnnouncementPublished && h.d.Notifications.CanSendTo(ctx, sent[i].Audience) {
			p.CanRetract[sent[i].ID] = true
		}
	}
	p.buildTable(v, termTable(r, "retract"), sent)
	web.Render(w, r, status, v, announcementsView(v, h.commsShell(r, v, "sent"), p))
}

// buildTable filters the sent announcements (status tab, search, audience, priority), counts what
// each tab and filter would show, and cuts the page.
func (p *announcementsPage) buildTable(v web.View, t web.Table, sent []notification.Sent) {
	status, search, audience, priority := t.Get("status"), t.Get("q"), t.Get("audience"), t.Get("priority")
	if status != string(notification.AnnouncementPublished) && status != string(notification.AnnouncementRetracted) {
		status = ""
	}
	tabs, audiences, priorities := map[string]int{}, map[string]int{}, map[string]int{}
	var rows []notification.Sent
	for _, s := range sent {
		if search != "" && !matches(search, s.TitleEN, s.TitleFR, audienceText(v, p.Labels, s.Audience)) {
			continue
		}
		inTab := status == "" || string(s.Status) == status
		toAudience := audience == "" || string(s.Audience.Type) == audience
		prio := priorityOf(s)
		ofPriority := priority == "" || prio == priority
		if toAudience && ofPriority {
			tabs[""]++
			tabs[string(s.Status)]++
		}
		if inTab && ofPriority {
			audiences[string(s.Audience.Type)]++
		}
		if inTab && toAudience {
			priorities[prio]++
		}
		if inTab && toAudience && ofPriority {
			rows = append(rows, s)
		}
	}
	p.Filtered = search != "" || audience != "" || priority != ""
	p.Tabs = []c.Tab{
		termTab(t, "status", "", v.T("web.admin.announcements.tab.all"), tabs[""]),
		termTab(t, "status", string(notification.AnnouncementPublished), v.T("web.admin.announcements.status.published"), tabs[string(notification.AnnouncementPublished)]),
		termTab(t, "status", string(notification.AnnouncementRetracted), v.T("web.admin.announcements.status.retracted"), tabs[string(notification.AnnouncementRetracted)]),
	}
	p.Search = termSearch(t, v.T("web.admin.announcements.search"))
	to := web.Filter{Key: "audience", Label: v.T("web.admin.announcements.col.audience")}
	for _, a := range []notification.AudienceType{notification.AudienceInstitution, notification.AudienceFaculty,
		notification.AudienceDepartment, notification.AudienceProgramme} {
		if audiences[string(a)] > 0 || audience == string(a) {
			to.Options = append(to.Options, web.FilterValue{Value: string(a), Label: v.T("web.admin.announcements.audience." + string(a)), Count: audiences[string(a)]})
		}
	}
	prio := web.Filter{Key: "priority", Label: v.T("web.admin.announcements.priority"), Options: []web.FilterValue{
		{Value: "critical", Label: v.T("web.admin.announcements.critical_label"), Count: priorities["critical"]},
		{Value: "normal", Label: v.T("web.admin.announcements.priority_normal"), Count: priorities["normal"]},
	}}
	p.FilterBar = t.Filters(v, v.T(plural(len(rows), "web.admin.announcements.match_one", "web.admin.announcements.match_many")), len(rows), to, prio)
	p.Sent = web.Slice(&t, rows)
	p.Pager = t.Pager(v, len(rows), len(p.Sent))
	p.T = t
	p.Bulk = nil
	if slices.ContainsFunc(p.Sent, func(s notification.Sent) bool { return p.CanRetract[s.ID] }) {
		p.Bulk = &c.BulkProps{Form: "announcements-bulk", Action: "/admin/announcements/bulk", Hidden: termBulk(v, t, "done"),
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{
				{Label: v.T("web.admin.announcements.retract"), Value: "retract", Danger: true,
					Confirm: v.T("web.admin.announcements.bulk.retract_body"), Submit: v.T("web.admin.announcements.bulk.retract_submit")}}}
	}
}

// bulkAnnouncements retracts the announcements ticked in my sent list, each with its own service
// call (the same rights, audit and version check as one at a time). The answer is the list
// again, with how many were retracted and each one that wasn't, by title.
func (h *handlers) bulkAnnouncements(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.announcements.title")
	b := web.BulkOf(r, "/admin/announcements")
	if b.Do != "retract" {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	sent, err := h.d.Notifications.SentByMe(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	byID := map[uuid.UUID]notification.Sent{}
	for _, s := range sent {
		byID[s.ID] = s
	}
	var run web.BulkRun
	for _, it := range b.Items {
		s, ok := byID[it.ID]
		if !ok {
			continue // not one of mine: ignored
		}
		if s.Status != notification.AnnouncementPublished {
			run.Add(sentTitle(v, s), v.T("web.admin.announcements.bulk.already_retracted"))
			continue
		}
		_, err := h.d.Notifications.Retract(ctx, s.ID, it.Version)
		run.Add(sentTitle(v, s), bulkWhy(v, err))
	}
	report := run.Report(v, v.T(plural(run.OK, "web.admin.announcements.bulk.retracted_one", "web.admin.announcements.bulk.retracted")),
		v.T(plural(len(run.Failed), "web.structure.bulk.failed_one", "web.structure.bulk.failed")))
	h.renderAnnouncements(w, web.Replay(w, r, b, report), http.StatusOK, "")
}

func priorityOf(s notification.Sent) string {
	if s.Critical {
		return "critical"
	}
	return "normal"
}

func (h *handlers) retractAnnouncement(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	if _, err := h.d.Notifications.Retract(r.Context(), id, version); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.admin.announcements.title")
		r.URL.RawQuery = ""
		w.Header().Set("HX-Replace-Url", "/admin/announcements")
		h.renderAnnouncements(w, r, http.StatusUnprocessableEntity, message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/announcements?done=retracted")
}

// ---------- compose ----------

func (h *handlers) composeAnnouncement(w http.ResponseWriter, r *http.Request) {
	h.renderCompose(w, r, http.StatusOK, &composeForm{Errs: map[string]string{}})
}

func (h *handlers) renderCompose(w http.ResponseWriter, r *http.Request, status int, f *composeForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.announcements.new")
	if !h.d.Notifications.CanAnnounce(ctx) {
		h.problem(w, r, forbidden())
		return
	}
	p := composePage{Options: h.audienceOptions(ctx, v), Levels: levelOptions(v), Form: f}
	if f.Audience == "" && len(p.Options) > 0 {
		f.Audience = p.Options[0].Value
	}
	web.Render(w, r, status, v, composeView(v, h.commsShell(r, v, "new"), p))
}

func (h *handlers) sendAnnouncement(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.announcements.new")
	f := &composeForm{Audience: r.PostFormValue("audience"), Level: r.PostFormValue("level"),
		TitleEN: strings.TrimSpace(r.PostFormValue("titleEn")), BodyEN: strings.TrimSpace(r.PostFormValue("bodyEn")),
		TitleFR: strings.TrimSpace(r.PostFormValue("titleFr")), BodyFR: strings.TrimSpace(r.PostFormValue("bodyFr")),
		Critical: r.PostFormValue("critical") != "", Errs: map[string]string{}}
	fail := func() {
		w.Header().Set("HX-Replace-Url", "/admin/announcements/new")
		h.renderCompose(w, r, http.StatusUnprocessableEntity, f)
	}
	a, ok := parseAudience(f.Audience)
	if !ok {
		f.Errs["audience"] = v.T("web.admin.announcements.invalid.audience")
		fail()
		return
	}
	if f.Level != "" {
		n, err := strconv.Atoi(f.Level)
		if err != nil {
			f.Errs["level"] = v.T("web.admin.announcements.invalid.level")
			fail()
			return
		}
		a.Level = &n
	}
	_, err := h.d.Notifications.Announce(ctx, notification.AnnouncementInput{Audience: a, TitleEN: f.TitleEN, BodyEN: f.BodyEN,
		TitleFR: f.TitleFR, BodyFR: f.BodyFR, Critical: f.Critical})
	if err != nil {
		if denied(err) {
			f.Errs["audience"] = message(v.Locale, err)
			fail()
			return
		}
		if fe := fieldErrors(v.Locale, err); fe != nil {
			for k, m := range fe {
				switch {
				case strings.HasPrefix(k, "audience"):
					f.Errs["audience"] = m
				case k == "title" || k == "body":
					f.Errs["body"] = v.T("web.admin.announcements.invalid." + k)
				default:
					f.Alert = m
				}
			}
		} else {
			f.Alert = message(v.Locale, err)
		}
		fail()
		return
	}
	redirect(w, r, "/admin/announcements?done=sent")
}

// parseAudience reads "institution" or "faculty:<id>", "department:<id>", "programme:<id>".
func parseAudience(s string) (notification.Audience, bool) {
	if s == string(notification.AudienceInstitution) {
		return notification.Audience{Type: notification.AudienceInstitution}, true
	}
	kind, id, ok := strings.Cut(s, ":")
	u, err := uuid.Parse(id)
	if !ok || err != nil {
		return notification.Audience{}, false
	}
	switch t := notification.AudienceType(kind); t {
	case notification.AudienceFaculty, notification.AudienceDepartment, notification.AudienceProgramme:
		return notification.Audience{Type: t, ID: &u}, true
	}
	return notification.Audience{}, false
}

func audienceKey(a notification.Audience) string {
	if a.ID == nil {
		return string(a.Type)
	}
	return string(a.Type) + ":" + a.ID.String()
}

// audienceUnits are the faculties, departments and programmes an announcement can address.
type audienceUnit struct {
	Key   string
	Label string
	A     notification.Audience
}

func (h *handlers) audienceUnits(ctx context.Context, v web.View) []audienceUnit {
	out := []audienceUnit{{Key: "institution", Label: v.T("web.admin.announcements.audience.institution"),
		A: notification.Audience{Type: notification.AudienceInstitution}}}
	add := func(t notification.AudienceType, id uuid.UUID, label string) {
		id2 := id
		out = append(out, audienceUnit{Key: string(t) + ":" + id.String(), Label: label, A: notification.Audience{Type: t, ID: &id2}})
	}
	if s, err := h.d.Units.Structure(ctx, false); err == nil {
		for _, f := range s.Faculties {
			if f.Status != orgunit.StatusActive {
				continue
			}
			add(notification.AudienceFaculty, f.ID, v.T("web.admin.announcements.audience.faculty")+" · "+f.Name(v.Locale))
			for _, d := range f.Departments {
				if d.Status == orgunit.StatusActive {
					add(notification.AudienceDepartment, d.ID, v.T("web.admin.announcements.audience.department")+" · "+d.Name(v.Locale))
				}
			}
		}
	}
	active := programme.StatusActive
	if page, err := h.d.Programmes.List(ctx, programme.Filter{Status: &active}, 500); err == nil {
		for _, p := range page.Items {
			name := p.NameEN
			if v.Locale == "fr" {
				name = p.NameFR
			}
			add(notification.AudienceProgramme, p.ID, v.T("web.admin.announcements.audience.programme")+" · "+p.Code+" "+name)
		}
	}
	return out
}

// audienceOptions are the audiences the caller may send to.
func (h *handlers) audienceOptions(ctx context.Context, v web.View) []c.Option {
	var out []c.Option
	for _, u := range h.audienceUnits(ctx, v) {
		if h.d.Notifications.CanSendTo(ctx, u.A) {
			out = append(out, c.Option{Value: u.Key, Label: u.Label})
		}
	}
	return out
}

func (h *handlers) audienceLabels(ctx context.Context, v web.View) map[string]string {
	out := map[string]string{}
	for _, u := range h.audienceUnits(ctx, v) {
		out[u.Key] = u.Label
	}
	return out
}

func levelOptions(v web.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.admin.announcements.all_levels")}}
	for l := 100; l <= 800; l += 100 {
		out = append(out, c.Option{Value: strconv.Itoa(l), Label: levelText(v, l)})
	}
	return out
}

// audienceText is who an announcement went to: "Faculty · Science · level 200".
func audienceText(v web.View, labels map[string]string, a notification.Audience) string {
	label := labels[audienceKey(a)]
	if label == "" {
		label = v.T("web.admin.announcements.audience." + string(a.Type))
	}
	if a.Level != nil {
		label += " · " + levelText(v, *a.Level)
	}
	return label
}

func sentTitle(v web.View, s notification.Sent) string {
	t, _ := s.Text(v.Locale)
	return t
}
