-- +goose Up
-- M02 curriculum versions (PRD Wave 0 §M02, Admin Flows A-07, State Machines §2.5,
-- BR-FND-008 to 011). A version lists, level by level and semester by semester, the courses
-- a programme's students take: core courses, and elective groups with a minimum of credits.
-- It goes HOD → Vice-Dean programmes → Dean → DVC teaching (senate), then is locked.
-- Active / superseded are not stored: they follow from the intake year (from_year) of the
-- approved versions of the programme.

create table curriculum_versions (
  id            uuid not null,
  tenant_id     uuid not null,
  programme_id  uuid not null,
  department_id uuid not null,      -- the programme's owning department, for scope checks
  number        int  not null,      -- v1, v2 … per programme
  from_year     int  not null check (from_year between 2000 and 2100), -- first intake: 2027 = 2027/28
  notes         text not null default '',
  status        text not null check (status in ('draft', 'at_vice_dean', 'at_dean', 'at_senate', 'returned', 'approved')),
  copied_from   uuid,
  submitted_by  uuid,
  submitted_at  timestamptz,
  approved_at   timestamptz,
  version       int  not null default 1,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, programme_id) references programmes (tenant_id, id),
  unique (tenant_id, programme_id, number),
  unique (tenant_id, programme_id, from_year)  -- one version per intake year
);
create index curriculum_versions_status on curriculum_versions (tenant_id, status, programme_id);
select enable_tenant_rls('curriculum_versions');

create table curriculum_groups (     -- elective groups: "at least 6 credits from Group A"
  tenant_id   uuid not null,
  version_id  uuid not null,
  code        text not null,
  level       int  not null check (level between 1 and 8),
  semester    int  not null check (semester between 1 and 2),
  option_code text not null default '',  -- '' = every student of the level
  name_en     text not null,
  name_fr     text not null,
  min_credits int  not null check (min_credits between 1 and 60),
  primary key (tenant_id, version_id, code),
  foreign key (tenant_id, version_id) references curriculum_versions (tenant_id, id) on delete cascade
);
select enable_tenant_rls('curriculum_groups');

create table curriculum_entries (
  tenant_id   uuid not null,
  version_id  uuid not null,
  course_id   uuid not null,
  option_code text not null default '',  -- '' = every student of the level
  level       int  not null check (level between 1 and 8),
  semester    int  not null check (semester between 1 and 2),
  kind        text not null check (kind in ('core', 'elective')),
  group_code  text,                      -- elective entries only
  course_code text not null,             -- copied when saved (BR-FND-013: later changes don't apply)
  credits     int  not null check (credits between 1 and 30),
  primary key (tenant_id, version_id, course_id, option_code),
  foreign key (tenant_id, version_id) references curriculum_versions (tenant_id, id) on delete cascade,
  foreign key (tenant_id, version_id, group_code) references curriculum_groups (tenant_id, version_id, code) on delete cascade,
  check ((kind = 'core') = (group_code is null))
);
create index curriculum_entries_course on curriculum_entries (tenant_id, course_id);
select enable_tenant_rls('curriculum_entries');

create table curriculum_decisions (  -- the approval history: every submit, forward, return, approval
  id          uuid not null,
  tenant_id   uuid not null,
  version_id  uuid not null,
  stage       text not null check (stage in ('department', 'vice_dean', 'dean', 'senate', 'onboarding')),
  outcome     text not null check (outcome in ('submitted', 'forwarded', 'returned', 'approved')),
  decided_by  uuid,
  decided_at  timestamptz not null,
  comment     text not null default '',
  reference   text not null default '',  -- faculty board minute, senate resolution
  primary key (tenant_id, id),
  foreign key (tenant_id, version_id) references curriculum_versions (tenant_id, id) on delete cascade
);
create index curriculum_decisions_version on curriculum_decisions (tenant_id, version_id, decided_at);
select enable_tenant_rls('curriculum_decisions');

-- +goose Down
drop table curriculum_decisions, curriculum_entries, curriculum_groups, curriculum_versions;
