-- +goose Up
-- A-01 set-up wizard (Paper P0-01): what the six steps need beyond the profile, campuses and
-- modules already stored.

-- Step 2 · Identity: motto, where the school is, and its logo.
alter table institution_profiles
  add column motto   text not null default '' check (length(motto) <= 200),
  add column country text not null default '' check (country = '' or country ~ '^[A-Z]{2}$'), -- ISO 3166-1 alpha-2
  add column region  text not null default '' check (length(region) <= 100);

-- The logo itself: small, so kept here (behind a port, to move to the object store later).
create table institution_logos (
  tenant_id    uuid not null primary key,
  content_type text not null check (content_type in ('image/png', 'image/jpeg', 'image/webp')),
  file_name    text not null check (length(file_name) between 1 and 200),
  bytes        bytea not null check (length(bytes) between 1 and 1048576),
  sha256       bytea not null,
  updated_at   timestamptz not null,
  updated_by   uuid
);
select enable_tenant_rls('institution_logos');

-- Step 3 · Campuses: one campus is main; its address prints on official documents.
alter table campuses add column is_main boolean not null default false;
create unique index campuses_one_main on campuses (tenant_id) where is_main;
update campuses c set is_main = true                       -- schools that have campuses: the oldest
where c.id = (select id from campuses x where x.tenant_id = c.tenant_id and x.status = 'active'
              order by x.created_at, x.code limit 1);

-- The wizard's own progress: how far it got, the year it was set up for, who is editing.
-- One editor at a time: editor_id holds the step until editor_until (refreshed on each save).
create table setup_progress (
  tenant_id     uuid not null primary key,
  reached       int  not null default 1 check (reached between 1 and 7), -- 7 = all six saved
  first_year    text not null default '' check (first_year = '' or first_year ~ '^[0-9]{4}/[0-9]{4}$'),
  editor_id     uuid,
  editor_until  timestamptz,
  finished_at   timestamptz,
  version       int  not null default 1,
  updated_at    timestamptz not null,
  updated_by    uuid
);
select enable_tenant_rls('setup_progress');

-- +goose Down
drop table setup_progress;
drop index campuses_one_main;
alter table campuses drop column is_main;
drop table institution_logos;
alter table institution_profiles drop column motto, drop column country, drop column region;
