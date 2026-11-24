package notification

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/comms/notification/db"
	"unisys/internal/database"
)

// PGStore persists the module through the sqlc code in ./db.
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func q(ctx context.Context) (*db.Queries, uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return db.New(database.Conn(ctx)), tid, nil
}

func (PGStore) Insert(ctx context.Context, n Notification) (bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	params, err := json.Marshal(n.Params)
	if err != nil {
		return false, err
	}
	link, err := json.Marshal(n.Link.Params)
	if err != nil {
		return false, err
	}
	rows, err := dbq.InsertNotification(ctx, db.InsertNotificationParams{ID: n.ID, TenantID: tid, PersonID: n.PersonID, EventID: n.EventID,
		Kind: n.Kind, Params: params, LinkScreen: n.Link.Screen, LinkParams: link, Critical: n.Critical, CreatedAt: n.CreatedAt})
	return rows == 1, err
}

func fromNotification(r db.Notification) (Notification, error) {
	n := Notification{ID: r.ID, PersonID: r.PersonID, EventID: r.EventID, Kind: r.Kind, Params: map[string]string{},
		Link: Link{Screen: r.LinkScreen, Params: map[string]string{}}, Critical: r.Critical, CreatedAt: r.CreatedAt, ReadAt: r.ReadAt}
	if err := json.Unmarshal(r.Params, &n.Params); err != nil {
		return Notification{}, err
	}
	if err := json.Unmarshal(r.LinkParams, &n.Link.Params); err != nil {
		return Notification{}, err
	}
	return n, nil
}

func (PGStore) Personal(ctx context.Context, iq InboxQuery) ([]Notification, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.PersonalNotifications(ctx, db.PersonalNotificationsParams{TenantID: tid, PersonID: iq.PersonID,
		UnreadOnly: iq.UnreadOnly, Before: iq.Before, MaxRows: int32(iq.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Notification, 0, len(rows))
	for _, r := range rows {
		n, err := fromNotification(r)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (PGStore) MarkRead(ctx context.Context, person, id uuid.UUID, at time.Time) (bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	n, err := dbq.MarkNotificationRead(ctx, db.MarkNotificationReadParams{TenantID: tid, PersonID: person, ID: id, ReadAt: &at})
	return n == 1, err
}

func (PGStore) MarkAllRead(ctx context.Context, person uuid.UUID, at time.Time) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.MarkAllNotificationsRead(ctx, db.MarkAllNotificationsReadParams{TenantID: tid, PersonID: person, ReadAt: &at})
}

func (PGStore) UnreadPersonal(ctx context.Context, person uuid.UUID) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := dbq.UnreadNotifications(ctx, db.UnreadNotificationsParams{TenantID: tid, PersonID: person})
	return int(n), err
}

// ---------- announcements ----------

func i32(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func intp(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func fromAnnouncement(r db.Announcement) Announcement {
	return Announcement{ID: r.ID, SenderID: r.SenderID, SenderName: r.SenderName,
		Audience: Audience{Type: AudienceType(r.AudienceType), ID: r.AudienceID, Level: intp(r.Level)},
		TitleEN:  r.TitleEn, TitleFR: r.TitleFr, BodyEN: r.BodyEn, BodyFR: r.BodyFr, Critical: r.Critical,
		Status: AnnouncementStatus(r.Status), PublishedAt: r.PublishedAt, RetractedAt: r.RetractedAt, Version: int(r.Version)}
}

func (PGStore) InsertAnnouncement(ctx context.Context, a Announcement) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertAnnouncement(ctx, db.InsertAnnouncementParams{ID: a.ID, TenantID: tid, SenderID: a.SenderID, SenderName: a.SenderName,
		AudienceType: string(a.Audience.Type), AudienceID: a.Audience.ID, Level: i32(a.Audience.Level), TitleEn: a.TitleEN,
		TitleFr: a.TitleFR, BodyEn: a.BodyEN, BodyFr: a.BodyFR, Critical: a.Critical, Status: string(a.Status),
		PublishedAt: a.PublishedAt, RetractedAt: a.RetractedAt, Version: int32(a.Version)})
}

func (PGStore) GetAnnouncement(ctx context.Context, id uuid.UUID, forUpdate bool) (Announcement, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Announcement{}, err
	}
	var r db.Announcement
	if forUpdate {
		r, err = dbq.GetAnnouncementForUpdate(ctx, db.GetAnnouncementForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetAnnouncement(ctx, db.GetAnnouncementParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Announcement{}, ErrAnnouncementNotFound
	}
	if err != nil {
		return Announcement{}, err
	}
	return fromAnnouncement(r), nil
}

func (PGStore) UpdateAnnouncement(ctx context.Context, a Announcement) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateAnnouncement(ctx, db.UpdateAnnouncementParams{TenantID: tid, ID: a.ID, Status: string(a.Status),
		RetractedAt: a.RetractedAt, Version: int32(a.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrAnnouncementStale
	}
	return nil
}

// placement is the query's audience keys; a reader who isn't a student matches nothing but the
// institution, and the service doesn't ask for them.
func placement(iq InboxQuery) (fac, dept, prog *uuid.UUID, level *int32) {
	if p := iq.Placement; p != nil {
		l := int32(p.Level)
		return &p.FacultyID, &p.DepartmentID, &p.ProgrammeID, &l
	}
	return nil, nil, nil, nil
}

func muted(list []AudienceType) []string {
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, string(m))
	}
	return out
}

func (PGStore) Announcements(ctx context.Context, iq InboxQuery) ([]AnnouncementItem, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	fac, dept, prog, level := placement(iq)
	rows, err := dbq.InboxAnnouncements(ctx, db.InboxAnnouncementsParams{PersonID: iq.PersonID, TenantID: tid, FacultyID: fac,
		DepartmentID: dept, ProgrammeID: prog, Level: level, Muted: muted(iq.Muted), UnreadOnly: iq.UnreadOnly, Before: iq.Before,
		MaxRows: int32(iq.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]AnnouncementItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, AnnouncementItem{Announcement: fromAnnouncement(db.Announcement{ID: r.ID, SenderID: r.SenderID,
			SenderName: r.SenderName, AudienceType: r.AudienceType, AudienceID: r.AudienceID, Level: r.Level, TitleEn: r.TitleEn,
			TitleFr: r.TitleFr, BodyEn: r.BodyEn, BodyFr: r.BodyFr, Critical: r.Critical, Status: r.Status, PublishedAt: r.PublishedAt,
			RetractedAt: r.RetractedAt, Version: r.Version}), ReadAt: r.ReadAt})
	}
	return out, nil
}

func (PGStore) UnreadAnnouncements(ctx context.Context, iq InboxQuery) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	fac, dept, prog, level := placement(iq)
	n, err := dbq.UnreadAnnouncements(ctx, db.UnreadAnnouncementsParams{TenantID: tid, FacultyID: fac, DepartmentID: dept,
		ProgrammeID: prog, Level: level, Muted: muted(iq.Muted), PersonID: iq.PersonID})
	return int(n), err
}

func (PGStore) MarkAnnouncementRead(ctx context.Context, person, id uuid.UUID, at time.Time) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.MarkAnnouncementRead(ctx, db.MarkAnnouncementReadParams{TenantID: tid, AnnouncementID: id, PersonID: person, ReadAt: at})
}

func (PGStore) MarkAllAnnouncementsRead(ctx context.Context, iq InboxQuery, at time.Time) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	fac, dept, prog, level := placement(iq)
	return dbq.MarkAllAnnouncementsRead(ctx, db.MarkAllAnnouncementsReadParams{PersonID: iq.PersonID, ReadAt: at, TenantID: tid,
		FacultyID: fac, DepartmentID: dept, ProgrammeID: prog, Level: level})
}

func (PGStore) Sent(ctx context.Context, f SentFilter) ([]Announcement, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.SentAnnouncements(ctx, db.SentAnnouncementsParams{TenantID: tid, SenderID: f.SenderID, MaxRows: int32(f.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Announcement, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromAnnouncement(r))
	}
	return out, nil
}

func (PGStore) ReadCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.AnnouncementReadCounts(ctx, db.AnnouncementReadCountsParams{TenantID: tid, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.AnnouncementID] = int(r.N)
	}
	return out, nil
}

// ---------- preferences ----------

func (PGStore) Mutes(ctx context.Context, person uuid.UUID) ([]AudienceType, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.Mutes(ctx, db.MutesParams{TenantID: tid, PersonID: person})
	if err != nil {
		return nil, err
	}
	out := make([]AudienceType, 0, len(rows))
	for _, r := range rows {
		out = append(out, AudienceType(r))
	}
	return out, nil
}

func (PGStore) SetMutes(ctx context.Context, person uuid.UUID, sources []AudienceType) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	if err := dbq.DeleteMutes(ctx, db.DeleteMutesParams{TenantID: tid, PersonID: person}); err != nil {
		return err
	}
	for _, s := range sources {
		if err := dbq.InsertMute(ctx, db.InsertMuteParams{TenantID: tid, PersonID: person, Source: string(s)}); err != nil {
			return err
		}
	}
	return nil
}
