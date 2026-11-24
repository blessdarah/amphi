package student

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// The inbox (Student flows S-26, Paper "S02-07/W07 Notifications", "S02-08 Announcement
// detail"): personal notifications and the announcements that reach the student, newest first;
// a filter by source and unread; opening an item marks it read and goes to the screen it names;
// the announcement sources the student mutes; one announcement in full.

// sources are the inbox filters, in order: everything, personal, then each announcement audience.
var sources = []string{"", string(notification.ItemPersonal), string(notification.AudienceInstitution), string(notification.AudienceFaculty),
	string(notification.AudienceDepartment), string(notification.AudienceProgramme)}

type inboxPage struct {
	Frame   homePage
	Source  string
	Unread  bool // only unread items
	Count   int  // unread, all sources
	Tabs    []c.Tab
	Read    []c.Tab // all · unread
	New     []inboxRow
	Earlier []inboxRow
	More    string // the next page's address, or ""
}

type inboxRow struct {
	Type, ID    string
	Title, Body string
	Meta        string // "Announcement · Registrar's office", or the notification's kind
	When        string
	Icon        c.IconName
	Tint        string
	Critical    bool
	Unread      bool
	Href        string // where opening it goes
}

func (h *handlers) inbox(w http.ResponseWriter, r *http.Request) {
	fp, ok := h.frame(w, r, sectionInbox)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.student.inbox.title")
	q := r.URL.Query()
	p := inboxPage{Frame: fp, Source: q.Get("source"), Unread: q.Get("unread") == "1"}
	if !slices.Contains(sources, p.Source) {
		p.Source = ""
	}
	f := notification.InboxFilter{Source: p.Source, UnreadOnly: p.Unread}
	if b := q.Get("before"); b != "" {
		if t, err := time.Parse(time.RFC3339Nano, b); err == nil {
			f.Before = &t
		}
	}
	in, err := h.d.Notifications.MyInbox(ctx, f)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	p.Count = in.Unread
	p.Frame.Unread = in.Unread
	p.Tabs, p.Read = inboxTabs(v, p.Source, p.Unread, in.Unread)
	now := dash.Now(ctx, h.d.Clock)
	today := dash.Today(now)
	for _, it := range in.Items {
		row := inboxRowOf(v, now, it)
		if row.Unread || !dash.Today(it.At.In(now.Location())).Before(today) {
			p.New = append(p.New, row)
		} else {
			p.Earlier = append(p.Earlier, row)
		}
	}
	if in.Next != nil {
		p.More = inboxHref(p.Source, p.Unread, in.Next.Format(time.RFC3339Nano))
	}
	web.Render(w, r, http.StatusOK, v, inboxView(v, p))
}

// inboxHref is the inbox's address with its filters.
func inboxHref(source string, unread bool, before string) string {
	q := url.Values{}
	if source != "" {
		q.Set("source", source)
	}
	if unread {
		q.Set("unread", "1")
	}
	if before != "" {
		q.Set("before", before)
	}
	if len(q) == 0 {
		return "/inbox"
	}
	return "/inbox?" + q.Encode()
}

func inboxTabs(v web.View, source string, unread bool, count int) ([]c.Tab, []c.Tab) {
	var tabs []c.Tab
	for _, s := range sources {
		key := s
		if key == "" {
			key = "all"
		}
		tabs = append(tabs, c.Tab{Label: v.T("web.student.inbox.source." + key), Href: inboxHref(s, unread, ""), Active: s == source})
	}
	n := ""
	if count > 0 {
		n = strconv.Itoa(count)
	}
	read := []c.Tab{
		{Label: v.T("web.student.inbox.all"), Href: inboxHref(source, false, ""), Active: !unread},
		{Label: v.T("web.student.inbox.unread"), Href: inboxHref(source, true, ""), Active: unread, Count: n},
	}
	return tabs, read
}

func inboxRowOf(v web.View, now time.Time, it notification.Item) inboxRow {
	row := inboxRow{Type: string(it.Type), ID: it.ID.String(), Title: it.Title, Body: it.Body, When: stamp(v, now, it.At),
		Critical: it.Critical, Unread: it.ReadAt == nil, Href: linkHref(it), Icon: c.IconBell, Tint: "blue"}
	if it.Type == notification.ItemAnnouncement {
		row.Icon, row.Tint = c.IconInbox, "lilac"
		row.Meta = join(v.T("web.student.inbox.announcement"), it.SenderName)
		return row
	}
	switch it.Link.Screen {
	case notification.ScreenFees, notification.ScreenReceipt, notification.ScreenPayment, notification.ScreenBankSlip:
		row.Icon, row.Tint = c.IconMoney, "sage"
	case notification.ScreenDocuments:
		row.Icon, row.Tint = c.IconUpload, "sun"
	case notification.ScreenProfile:
		row.Icon, row.Tint = c.IconIDCard, "peach"
	case notification.ScreenRegistration:
		row.Icon, row.Tint = c.IconBook, "teal"
	}
	return row
}

// openItem marks an item read, then goes to the screen it names. A form, so it carries the
// CSRF token and works without JavaScript.
func (h *handlers) openItem(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	t := notification.ItemType(r.PathValue("type"))
	if err != nil || (t != notification.ItemPersonal && t != notification.ItemAnnouncement) {
		web.NotFound(w, r)
		return
	}
	if err := h.d.Notifications.MarkRead(r.Context(), t, id); err != nil {
		web.NotFound(w, r)
		return
	}
	to := web.SafePath(r.FormValue("to"), "/inbox")
	if t == notification.ItemAnnouncement {
		to = "/inbox/announcements/" + id.String()
	}
	redirect(w, r, to)
}

func (h *handlers) readAll(w http.ResponseWriter, r *http.Request) {
	if err := h.d.Notifications.MarkAllRead(r.Context()); err != nil {
		fp, ok := h.frame(w, r, sectionInbox)
		if ok {
			h.recordsProblem(w, r, fp, err)
		}
		return
	}
	redirect(w, r, web.SafePath(r.FormValue("next"), "/inbox"))
}

// ---------- mute preferences ----------

type prefsPage struct {
	Frame   homePage
	Sources []prefRow
	Saved   bool
	Error   string
}

type prefRow struct {
	Source, Label, Body string
	On                  bool // shown: not muted
}

func (h *handlers) preferences(w http.ResponseWriter, r *http.Request) {
	h.renderPreferences(w, r, http.StatusOK, "")
}

func (h *handlers) renderPreferences(w http.ResponseWriter, r *http.Request, status int, problem string) {
	fp, ok := h.frame(w, r, sectionInbox)
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.inbox.prefs.title")
	prefs, err := h.d.Notifications.MyPreferences(r.Context())
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	p := prefsPage{Frame: fp, Saved: r.URL.Query().Get("saved") == "1", Error: problem}
	for _, s := range notification.Sources {
		p.Sources = append(p.Sources, prefRow{Source: string(s), Label: v.T("web.student.inbox.source." + string(s)),
			Body: v.T("web.student.inbox.prefs." + string(s)), On: !slices.Contains(prefs.Muted, s)})
	}
	web.Render(w, r, status, v, preferencesView(v, p))
}

// savePreferences mutes every source the student switched off.
func (h *handlers) savePreferences(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	var p notification.Preferences
	for _, s := range notification.Sources {
		if r.PostForm.Get("show_"+string(s)) == "" {
			p.Muted = append(p.Muted, s)
		}
	}
	if _, err := h.d.Notifications.SetPreferences(r.Context(), p); err != nil {
		v := web.NewView(r, "web.student.inbox.prefs.title")
		h.renderPreferences(w, r, http.StatusUnprocessableEntity, message(v.Locale, err))
		return
	}
	redirect(w, r, "/inbox/preferences?saved=1")
}

// ---------- one announcement ----------

type announcementPage struct {
	Frame    homePage
	Title    string
	Sender   string
	Source   string
	When     string
	Critical bool
	Paras    []string
}

func (h *handlers) announcement(w http.ResponseWriter, r *http.Request) {
	fp, ok := h.frame(w, r, sectionInbox)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	it, err := h.d.Notifications.GetAnnouncement(ctx, id)
	if err != nil {
		h.recordsProblem(w, r, fp, err)
		return
	}
	v := web.NewView(r, "web.student.inbox.announcement")
	v.Title = it.Title
	p := announcementPage{Frame: fp, Title: it.Title, Sender: it.SenderName, Critical: it.Critical,
		When: stamp(v, dash.Now(ctx, h.d.Clock), it.At)}
	if it.Source != "" {
		p.Source = v.T("web.student.inbox.source." + string(it.Source))
	}
	for _, para := range strings.Split(strings.ReplaceAll(it.Body, "\r\n", "\n"), "\n\n") {
		if para = strings.TrimSpace(para); para != "" {
			p.Paras = append(p.Paras, para)
		}
	}
	web.Render(w, r, http.StatusOK, v, announcementView(v, p))
}
