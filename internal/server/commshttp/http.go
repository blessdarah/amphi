package commshttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/comms/notification"
)

// ---------- wire types ----------

type LinkWire struct {
	Screen string            `json:"screen" enum:"profile,documents,fees,receipt,payment,bank_slip,registration,announcement" doc:"Where the student acts"`
	Params map[string]string `json:"params,omitempty" doc:"What that screen needs, e.g. receiptId"`
}

type ItemWire struct {
	Type       string     `json:"type" enum:"personal,announcement"`
	ID         string     `json:"id" format:"uuid"`
	Kind       string     `json:"kind,omitempty" doc:"Personal: what happened, e.g. payment_confirmed"`
	Source     string     `json:"source,omitempty" enum:"institution,faculty,department,programme" doc:"Announcement: its audience"`
	SenderName string     `json:"senderName,omitempty"`
	Title      string     `json:"title" doc:"In the caller's language; never a mark, balance or health detail (BR-ACCESS-007)"`
	Body       string     `json:"body"`
	Link       LinkWire   `json:"link"`
	Critical   bool       `json:"critical"`
	At         time.Time  `json:"at"`
	ReadAt     *time.Time `json:"readAt,omitempty"`
}

type InboxInput struct {
	Source string `query:"source" enum:"personal,institution,faculty,department,programme" doc:"Empty: everything"`
	Unread bool   `query:"unread" doc:"Only unread items"`
	Before string `query:"before" format:"date-time" doc:"The next cursor from the previous page"`
	Limit  int    `query:"limit" minimum:"0" maximum:"100" doc:"Default 30"`
}

type InboxOutput struct {
	Body struct {
		Items  []ItemWire `json:"items"`
		Unread int        `json:"unread"`
		Next   *time.Time `json:"next,omitempty" doc:"Pass as before= for older items"`
	}
}

type UnreadOutput struct {
	Body struct {
		Unread int `json:"unread"`
	}
}

type ReadInput struct {
	ItemType string `path:"itemType" enum:"personal,announcement"`
	ItemID   string `path:"itemId" format:"uuid"`
}

type PreferencesWire struct {
	Muted []string `json:"muted" doc:"Announcement sources to hide: institution, faculty, department, programme. Personal notifications and critical announcements always show"`
}

type PreferencesOutput struct{ Body PreferencesWire }

type SetPreferencesInput struct{ Body PreferencesWire }

type AudienceWire struct {
	Type  string  `json:"type" enum:"institution,faculty,department,programme"`
	ID    *string `json:"id,omitempty" format:"uuid" doc:"The faculty, department or programme; empty for the institution"`
	Level *int    `json:"level,omitempty" minimum:"100" maximum:"800" doc:"Only this level"`
}

type AnnouncementWire struct {
	ID          string       `json:"id" format:"uuid"`
	Audience    AudienceWire `json:"audience"`
	SenderName  string       `json:"senderName,omitempty"`
	TitleEn     string       `json:"titleEn,omitempty"`
	TitleFr     string       `json:"titleFr,omitempty"`
	BodyEn      string       `json:"bodyEn,omitempty"`
	BodyFr      string       `json:"bodyFr,omitempty"`
	Critical    bool         `json:"critical"`
	Status      string       `json:"status" enum:"published,retracted"`
	PublishedAt time.Time    `json:"publishedAt"`
	RetractedAt *time.Time   `json:"retractedAt,omitempty"`
	Reach       int          `json:"reach" doc:"Active students enrolled this year that it reaches"`
	Reads       int          `json:"reads"`
	Version     int          `json:"version"`
}

type AnnouncementOutput struct{ Body AnnouncementWire }

type AnnouncementsOutput struct {
	Body struct {
		Items []AnnouncementWire `json:"items"`
	}
}

type CreateAnnouncementInput struct {
	Body struct {
		Audience AudienceWire `json:"audience"`
		TitleEn  string       `json:"titleEn,omitempty" maxLength:"120"`
		TitleFr  string       `json:"titleFr,omitempty" maxLength:"120"`
		BodyEn   string       `json:"bodyEn,omitempty" maxLength:"4000"`
		BodyFr   string       `json:"bodyFr,omitempty" maxLength:"4000"`
		Critical bool         `json:"critical,omitempty" doc:"Students can't mute it"`
	}
}

type AnnouncementIDInput struct {
	AnnouncementID string `path:"announcementId" format:"uuid"`
}

type RetractInput struct {
	AnnouncementID string `path:"announcementId" format:"uuid"`
	Body           struct {
		Version int `json:"version" minimum:"1"`
	}
}

type ItemOutput struct{ Body ItemWire }

// ---------- mapping ----------

func toItem(i notification.Item) ItemWire {
	return ItemWire{Type: string(i.Type), ID: i.ID.String(), Kind: i.Kind, Source: string(i.Source), SenderName: i.SenderName,
		Title: i.Title, Body: i.Body, Link: LinkWire{Screen: i.Link.Screen, Params: i.Link.Params}, Critical: i.Critical, At: i.At,
		ReadAt: i.ReadAt}
}

func toAnnouncement(s notification.Sent) AnnouncementWire {
	a := s.Announcement
	w := AnnouncementWire{ID: a.ID.String(), Audience: AudienceWire{Type: string(a.Audience.Type), Level: a.Audience.Level},
		SenderName: a.SenderName, TitleEn: a.TitleEN, TitleFr: a.TitleFR, BodyEn: a.BodyEN, BodyFr: a.BodyFR, Critical: a.Critical,
		Status: string(a.Status), PublishedAt: a.PublishedAt, RetractedAt: a.RetractedAt, Reach: s.Reach, Reads: s.Reads, Version: a.Version}
	if a.Audience.ID != nil {
		id := a.Audience.ID.String()
		w.Audience.ID = &id
	}
	return w
}

func must(s string) uuid.UUID { id, _ := uuid.Parse(s); return id } // the schema checked the format

var errs = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}

func op(id, method, path, tag, summary string, module bool) huma.Operation {
	o := huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{tag}, Summary: summary, Errors: errs}
	if module {
		o.Metadata = map[string]any{"module": "M28"}
	}
	return o
}

// Register adds the inbox (core: every flow ends in a notification) and announcements (M28).
func Register(api huma.API, s *notification.Service) {
	huma.Register(api, op("getMyInbox", http.MethodGet, "/v1/me/inbox", tagInbox,
		"My notifications and the announcements that reach me, newest first (S-26)", false),
		func(ctx context.Context, in *InboxInput) (*InboxOutput, error) {
			f := notification.InboxFilter{Source: in.Source, UnreadOnly: in.Unread, Limit: in.Limit}
			if in.Before != "" {
				t, err := time.Parse(time.RFC3339Nano, in.Before)
				if err != nil {
					return nil, huma.Error422UnprocessableEntity("before: a date-time")
				}
				f.Before = &t
			}
			inbox, err := s.MyInbox(ctx, f)
			if err != nil {
				return nil, err
			}
			out := &InboxOutput{}
			out.Body.Items, out.Body.Unread, out.Body.Next = make([]ItemWire, 0, len(inbox.Items)), inbox.Unread, inbox.Next
			for _, i := range inbox.Items {
				out.Body.Items = append(out.Body.Items, toItem(i))
			}
			return out, nil
		})

	huma.Register(api, op("getMyUnreadCount", http.MethodGet, "/v1/me/inbox/unread-count", tagInbox, "The inbox badge", false),
		func(ctx context.Context, _ *struct{}) (*UnreadOutput, error) {
			n, err := s.UnreadCount(ctx)
			if err != nil {
				return nil, err
			}
			out := &UnreadOutput{}
			out.Body.Unread = n
			return out, nil
		})

	read := op("markInboxItemRead", http.MethodPost, "/v1/me/inbox/{itemType}/{itemId}/read", tagInbox, "Mark one item read", false)
	read.DefaultStatus = http.StatusNoContent
	huma.Register(api, read, func(ctx context.Context, in *ReadInput) (*struct{}, error) {
		return nil, s.MarkRead(ctx, notification.ItemType(in.ItemType), must(in.ItemID))
	})

	all := op("markInboxRead", http.MethodPost, "/v1/me/inbox/read-all", tagInbox, "Mark everything read", false)
	all.DefaultStatus = http.StatusNoContent
	huma.Register(api, all, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, s.MarkAllRead(ctx)
	})

	prefs := func(p notification.Preferences, err error) (*PreferencesOutput, error) {
		if err != nil {
			return nil, err
		}
		out := &PreferencesOutput{Body: PreferencesWire{Muted: []string{}}}
		for _, m := range p.Muted {
			out.Body.Muted = append(out.Body.Muted, string(m))
		}
		return out, nil
	}
	huma.Register(api, op("getMyNotificationPreferences", http.MethodGet, "/v1/me/notification-preferences", tagInbox,
		"The announcement sources I muted (US-M28-04)", false),
		func(ctx context.Context, _ *struct{}) (*PreferencesOutput, error) { return prefs(s.MyPreferences(ctx)) })
	huma.Register(api, op("setMyNotificationPreferences", http.MethodPut, "/v1/me/notification-preferences", tagInbox,
		"Mute announcement sources. The language is the one on /v1/me", false),
		func(ctx context.Context, in *SetPreferencesInput) (*PreferencesOutput, error) {
			p := notification.Preferences{}
			for _, m := range in.Body.Muted {
				p.Muted = append(p.Muted, notification.AudienceType(m))
			}
			return prefs(s.SetPreferences(ctx, p))
		})

	one := func(v notification.Sent, err error) (*AnnouncementOutput, error) {
		if err != nil {
			return nil, err
		}
		return &AnnouncementOutput{Body: toAnnouncement(v)}, nil
	}

	create := op("createAnnouncement", http.MethodPost, "/v1/announcements", tagAnnouncements,
		"Send an announcement to students in my scope (US-M28-06, BR-OPS-002)", true)
	create.DefaultStatus = http.StatusCreated
	create.Description = "The whole institution needs an institution-wide role (Registrar, Vice-Chancellor, Director of Student Affairs); " +
		"a faculty its Dean; a department or one of its programmes its HOD. Write in English, French or both."
	huma.Register(api, create, func(ctx context.Context, in *CreateAnnouncementInput) (*AnnouncementOutput, error) {
		b := in.Body
		aud := notification.Audience{Type: notification.AudienceType(b.Audience.Type), Level: b.Audience.Level}
		if b.Audience.ID != nil {
			id := must(*b.Audience.ID)
			aud.ID = &id
		}
		return one(s.Announce(ctx, notification.AnnouncementInput{Audience: aud, TitleEN: b.TitleEn, TitleFR: b.TitleFr,
			BodyEN: b.BodyEn, BodyFR: b.BodyFr, Critical: b.Critical}))
	})

	huma.Register(api, op("listMyAnnouncements", http.MethodGet, "/v1/announcements", tagAnnouncements,
		"What I sent, with reach and reads (US-M28-08)", true),
		func(ctx context.Context, _ *struct{}) (*AnnouncementsOutput, error) {
			list, err := s.SentByMe(ctx)
			if err != nil {
				return nil, err
			}
			out := &AnnouncementsOutput{}
			out.Body.Items = make([]AnnouncementWire, 0, len(list))
			for _, x := range list {
				out.Body.Items = append(out.Body.Items, toAnnouncement(x))
			}
			return out, nil
		})

	huma.Register(api, op("getAnnouncement", http.MethodGet, "/v1/announcements/{announcementId}", tagAnnouncements,
		"One announcement, for a student it reaches or someone who may send to its audience", false),
		func(ctx context.Context, in *AnnouncementIDInput) (*ItemOutput, error) {
			i, err := s.GetAnnouncement(ctx, must(in.AnnouncementID))
			if err != nil {
				return nil, err
			}
			return &ItemOutput{Body: toItem(i)}, nil
		})

	huma.Register(api, op("retractAnnouncement", http.MethodPost, "/v1/announcements/{announcementId}/retract", tagAnnouncements,
		"Take an announcement sent in error out of every inbox", true),
		func(ctx context.Context, in *RetractInput) (*AnnouncementOutput, error) {
			return one(s.Retract(ctx, must(in.AnnouncementID), in.Body.Version))
		})
}
