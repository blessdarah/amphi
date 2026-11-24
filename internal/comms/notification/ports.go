package notification

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// InboxQuery is one page of a person's inbox, newest first.
type InboxQuery struct {
	PersonID   uuid.UUID
	Placement  *Placement // nil: not a student, so no announcements
	Muted      []AudienceType
	UnreadOnly bool
	Before     *time.Time
	Limit      int
}

// AnnouncementItem is an announcement as one reader sees it.
type AnnouncementItem struct {
	Announcement
	ReadAt *time.Time
}

// SentFilter narrows a sender's list.
type SentFilter struct {
	SenderID *uuid.UUID // nil: every sender (an institution-wide reader)
	Limit    int
}

type Store interface {
	// notifications
	Insert(ctx context.Context, n Notification) (bool, error) // false: already made for this event and person
	Personal(ctx context.Context, q InboxQuery) ([]Notification, error)
	MarkRead(ctx context.Context, person, id uuid.UUID, at time.Time) (bool, error) // false: not this person's
	MarkAllRead(ctx context.Context, person uuid.UUID, at time.Time) error
	UnreadPersonal(ctx context.Context, person uuid.UUID) (int, error)

	// announcements
	InsertAnnouncement(ctx context.Context, a Announcement) error
	GetAnnouncement(ctx context.Context, id uuid.UUID, forUpdate bool) (Announcement, error)
	UpdateAnnouncement(ctx context.Context, a Announcement) error // bumps the version it was read at
	Announcements(ctx context.Context, q InboxQuery) ([]AnnouncementItem, error)
	UnreadAnnouncements(ctx context.Context, q InboxQuery) (int, error)
	MarkAnnouncementRead(ctx context.Context, person, id uuid.UUID, at time.Time) error
	MarkAllAnnouncementsRead(ctx context.Context, q InboxQuery, at time.Time) error
	Sent(ctx context.Context, f SentFilter) ([]Announcement, error)
	ReadCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)

	// preferences
	Mutes(ctx context.Context, person uuid.UUID) ([]AudienceType, error)
	SetMutes(ctx context.Context, person uuid.UUID, sources []AudienceType) error
}

// Students is what notifications read about students (from lifecycle/student and foundation).
type Students interface {
	PersonOf(ctx context.Context, studentID uuid.UUID) (uuid.UUID, error)
	// PlacementOf is a person's current placement as a student; nil if they aren't one.
	PlacementOf(ctx context.Context, personID uuid.UUID) (*Placement, error)
	// Reach counts the active students enrolled this year an audience includes.
	Reach(ctx context.Context, a Audience) (int, error)
}

// Units resolves an audience's org unit or programme: the department or faculty it sits in, for
// the sender's scope check (BR-OPS-002). ErrUnknownAudience if there is none.
type Units interface {
	OrgUnitOf(ctx context.Context, a Audience) (uuid.UUID, error)
}

// People names senders.
type People interface {
	Name(ctx context.Context, personID uuid.UUID) (string, error)
}
