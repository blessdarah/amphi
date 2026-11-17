-- +goose Up
-- M01 part C, the academic calendar (PRD Wave 0 §C, Admin Flows A-05, State Machines §1.3
-- and §2.1, BR-FND-004 to 006). Dates are civil dates in the institution's time zone, and
-- inclusive at both ends. Window states (scheduled → open → closed) are computed from the
-- dates, never stored.

-- Years: draft → published → closed. Years that already exist (seeded before this
-- migration) are in use, so they start published.
alter table academic_years
  add column status       text not null default 'draft' check (status in ('draft', 'published', 'closed')),
  add column version      int  not null default 1,
  add column published_at timestamptz,
  add column closed_at    timestamptz,
  add column created_at   timestamptz not null default now();
alter table academic_years no force row level security;
update academic_years set status = 'published', published_at = now();
alter table academic_years force row level security;

-- Semesters: numbered within the year, inside it, never overlapping (BR-FND-004). The
-- overlap check is in the domain, run while the year row is locked, so two editors can't
-- both slip a semester in.
create table semesters (
  id         uuid not null,
  tenant_id  uuid not null,
  year_id    uuid not null,
  number     int  not null check (number between 1 and 6),
  name_en    text not null,
  name_fr    text not null,
  starts_on  date not null,
  ends_on    date not null,
  version    int  not null default 1,
  created_at timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, year_id, number),
  foreign key (tenant_id, year_id) references academic_years (tenant_id, id) on delete cascade,
  check (ends_on >= starts_on)
);
select enable_tenant_rls('semesters');

-- Windows: typed periods inside a semester (BR-FND-005). faculty_id null = the
-- institution's window; set = a Dean's override for that faculty. One of each per type.
create table calendar_windows (
  id                uuid not null,
  tenant_id         uuid not null,
  semester_id       uuid not null,
  type              text not null check (type in ('course_registration', 'add_drop', 'lectures', 'ca_entry',
                      'exam_period', 'marks_deadline', 'deliberations', 'results_publication', 'resit_period',
                      'hall_application')),
  faculty_id        uuid,
  starts_on         date not null,
  ends_on           date not null,
  original_ends_on  date,                 -- set the first time an open window is extended
  version           int  not null default 1,
  created_at        timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, semester_id) references semesters (tenant_id, id) on delete cascade,
  check (ends_on >= starts_on)
);
create unique index calendar_windows_one_per_type on calendar_windows
  (tenant_id, semester_id, type, coalesce(faculty_id, '00000000-0000-0000-0000-000000000000'::uuid));
create index calendar_windows_lookup on calendar_windows (tenant_id, type, starts_on, ends_on);
select enable_tenant_rls('calendar_windows');

-- Public holidays and university closures (US-M01-16).
create table calendar_closures (
  id         uuid not null,
  tenant_id  uuid not null,
  year_id    uuid not null,
  kind       text not null check (kind in ('public_holiday', 'closure')),
  name_en    text not null,
  name_fr    text not null,
  starts_on  date not null,
  ends_on    date not null,
  created_at timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, year_id) references academic_years (tenant_id, id) on delete cascade,
  check (ends_on >= starts_on)
);
select enable_tenant_rls('calendar_closures');

-- +goose Down
drop table calendar_closures;
drop table calendar_windows;
drop table semesters;
alter table academic_years
  drop column created_at,
  drop column closed_at,
  drop column published_at,
  drop column version,
  drop column status;
