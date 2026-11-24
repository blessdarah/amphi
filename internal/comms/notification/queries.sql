-- sqlc queries for comms/notification → ./db (make gen-sql).

-- ---------- notifications ----------

-- name: InsertNotification :execrows
-- Once per event, person and channel: redelivering the event writes nothing.
insert into notifications (id, tenant_id, person_id, event_id, channel, kind, params, link_screen, link_params, critical, created_at)
values ($1, $2, $3, $4, 'in_app', $5, $6, $7, $8, $9, $10)
on conflict (tenant_id, event_id, person_id, channel) do nothing;

-- name: PersonalNotifications :many
select * from notifications
where tenant_id = sqlc.arg(tenant_id) and person_id = sqlc.arg(person_id)
  and (not sqlc.arg(unread_only)::bool or read_at is null)
  and (sqlc.narg(before)::timestamptz is null or created_at < sqlc.narg(before))
order by created_at desc, id
limit sqlc.arg(max_rows);

-- name: MarkNotificationRead :execrows
update notifications set read_at = coalesce(read_at, $4) where tenant_id = $1 and person_id = $2 and id = $3;

-- name: MarkAllNotificationsRead :exec
update notifications set read_at = $3 where tenant_id = $1 and person_id = $2 and read_at is null;

-- name: UnreadNotifications :one
select count(*)::int from notifications where tenant_id = $1 and person_id = $2 and read_at is null;

-- ---------- announcements ----------

-- name: InsertAnnouncement :exec
insert into announcements (id, tenant_id, sender_id, sender_name, audience_type, audience_id, level, title_en, title_fr,
                           body_en, body_fr, critical, status, published_at, retracted_at, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: GetAnnouncement :one
select * from announcements where tenant_id = $1 and id = $2;

-- name: GetAnnouncementForUpdate :one
select * from announcements where tenant_id = $1 and id = $2 for update;

-- name: UpdateAnnouncement :execrows
update announcements set status = $3, retracted_at = $4, version = version + 1
where tenant_id = $1 and id = $2 and version = $5;

-- name: InboxAnnouncements :many
-- The published announcements whose audience includes a student placed here, minus the sources
-- they muted (critical ones always show).
select a.id, a.sender_id, a.sender_name, a.audience_type, a.audience_id, a.level, a.title_en, a.title_fr, a.body_en,
       a.body_fr, a.critical, a.status, a.published_at, a.retracted_at, a.version, r.read_at
from announcements a
left join announcement_reads r on r.tenant_id = a.tenant_id and r.announcement_id = a.id and r.person_id = sqlc.arg(person_id)
where a.tenant_id = sqlc.arg(tenant_id) and a.status = 'published'
  and (a.audience_type = 'institution'
       or (a.audience_type = 'faculty' and a.audience_id = sqlc.arg(faculty_id))
       or (a.audience_type = 'department' and a.audience_id = sqlc.arg(department_id))
       or (a.audience_type = 'programme' and a.audience_id = sqlc.arg(programme_id)))
  and (a.level is null or a.level = sqlc.arg(level))
  and (a.critical or not (a.audience_type = any(sqlc.arg(muted)::text[])))
  and (not sqlc.arg(unread_only)::bool or r.read_at is null)
  and (sqlc.narg(before)::timestamptz is null or a.published_at < sqlc.narg(before))
order by a.published_at desc, a.id
limit sqlc.arg(max_rows);

-- name: UnreadAnnouncements :one
select count(*)::int
from announcements a
where a.tenant_id = sqlc.arg(tenant_id) and a.status = 'published'
  and (a.audience_type = 'institution'
       or (a.audience_type = 'faculty' and a.audience_id = sqlc.arg(faculty_id))
       or (a.audience_type = 'department' and a.audience_id = sqlc.arg(department_id))
       or (a.audience_type = 'programme' and a.audience_id = sqlc.arg(programme_id)))
  and (a.level is null or a.level = sqlc.arg(level))
  and (a.critical or not (a.audience_type = any(sqlc.arg(muted)::text[])))
  and not exists (select 1 from announcement_reads r
                  where r.tenant_id = a.tenant_id and r.announcement_id = a.id and r.person_id = sqlc.arg(person_id));

-- name: MarkAnnouncementRead :exec
insert into announcement_reads (tenant_id, announcement_id, person_id, read_at) values ($1, $2, $3, $4)
on conflict do nothing;

-- name: MarkAllAnnouncementsRead :exec
insert into announcement_reads (tenant_id, announcement_id, person_id, read_at)
select a.tenant_id, a.id, sqlc.arg(person_id), sqlc.arg(read_at)
from announcements a
where a.tenant_id = sqlc.arg(tenant_id) and a.status = 'published'
  and (a.audience_type = 'institution'
       or (a.audience_type = 'faculty' and a.audience_id = sqlc.arg(faculty_id))
       or (a.audience_type = 'department' and a.audience_id = sqlc.arg(department_id))
       or (a.audience_type = 'programme' and a.audience_id = sqlc.arg(programme_id)))
  and (a.level is null or a.level = sqlc.arg(level))
on conflict do nothing;

-- name: SentAnnouncements :many
select * from announcements
where tenant_id = sqlc.arg(tenant_id) and (sqlc.narg(sender_id)::uuid is null or sender_id = sqlc.narg(sender_id))
order by published_at desc
limit sqlc.arg(max_rows);

-- name: AnnouncementReadCounts :many
select announcement_id, count(*)::int as n from announcement_reads
where tenant_id = $1 and announcement_id = any(sqlc.arg(ids)::uuid[])
group by announcement_id;

-- ---------- preferences ----------

-- name: Mutes :many
select source from notification_mutes where tenant_id = $1 and person_id = $2 order by source;

-- name: DeleteMutes :exec
delete from notification_mutes where tenant_id = $1 and person_id = $2;

-- name: InsertMute :exec
insert into notification_mutes (tenant_id, person_id, source) values ($1, $2, $3);
