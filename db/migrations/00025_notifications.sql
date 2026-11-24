-- +goose Up
-- M28 communications, Wave 1 minimum (Student Flows S-26, PRD Wave 3 M28, ADR-013,
-- BR-ACCESS-007, BR-OPS-002). Domain events become personal notifications in one inbox, next to
-- announcements an office sends to an audience in its scope. Only the in-app channel exists
-- today; push, SMS and email will be rows of the same notification with their own channel.

-- Personal notifications, addressed to a person (a student may not have signed in yet). The text
-- is rendered when read, in the reader's language, from a template key and safe parameters:
-- never a mark, a balance or a health detail (BR-ACCESS-007).
create table notifications (
  id          uuid not null,
  tenant_id   uuid not null,
  person_id   uuid not null,
  event_id    uuid not null,          -- the outbox event it came from
  channel     text not null default 'in_app' check (channel in ('in_app')),
  kind        text not null,          -- template key: notification.<kind>.title / .body
  params      jsonb not null default '{}',
  link_screen text not null,          -- where the student acts (deep link)
  link_params jsonb not null default '{}',
  critical    bool not null default false,
  created_at  timestamptz not null,
  read_at     timestamptz,
  primary key (tenant_id, id),
  unique (tenant_id, event_id, person_id, channel)  -- once per event, recipient and channel
);
create index notifications_inbox on notifications (tenant_id, person_id, created_at desc);
create index notifications_unread on notifications (tenant_id, person_id) where read_at is null;
select enable_tenant_rls('notifications');

-- Announcements: one row, matched to students by their placement when the inbox is read, so a
-- faculty-wide message writes nothing per student. The audience can't reach beyond the sender's
-- scope (BR-OPS-002).
create table announcements (
  id            uuid not null,
  tenant_id     uuid not null,
  sender_id     uuid not null,         -- user
  sender_name   text not null,
  audience_type text not null check (audience_type in ('institution', 'faculty', 'department', 'programme')),
  audience_id   uuid,                  -- the faculty, department or programme
  level         int check (level between 100 and 800),
  title_en      text not null default '',
  title_fr      text not null default '',
  body_en       text not null default '',
  body_fr       text not null default '',
  critical      bool not null default false,  -- can't be muted
  status        text not null check (status in ('published', 'retracted')),
  published_at  timestamptz not null,
  retracted_at  timestamptz,
  version       int  not null default 1,
  primary key (tenant_id, id),
  check ((audience_type = 'institution') = (audience_id is null)),
  check (title_en <> '' or title_fr <> ''),
  check ((title_en = '') = (body_en = '') and (title_fr = '') = (body_fr = ''))
);
create index announcements_audience on announcements (tenant_id, audience_type, audience_id, published_at desc)
  where status = 'published';
create index announcements_sender on announcements (tenant_id, sender_id, published_at desc);
select enable_tenant_rls('announcements');

create table announcement_reads (
  tenant_id       uuid not null,
  announcement_id uuid not null,
  person_id       uuid not null,
  read_at         timestamptz not null,
  primary key (tenant_id, announcement_id, person_id),
  foreign key (tenant_id, announcement_id) references announcements (tenant_id, id) on delete cascade
);
select enable_tenant_rls('announcement_reads');

-- Announcement sources a student muted (US-M28-04). Critical announcements still show.
create table notification_mutes (
  tenant_id uuid not null,
  person_id uuid not null,
  source    text not null check (source in ('institution', 'faculty', 'department', 'programme')),
  primary key (tenant_id, person_id, source)
);
select enable_tenant_rls('notification_mutes');

-- +goose Down
drop table notification_mutes, announcement_reads, announcements, notifications;
