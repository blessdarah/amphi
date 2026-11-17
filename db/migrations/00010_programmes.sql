-- +goose Up
-- M02 programmes (PRD Wave 0 §M02 "Programme"). Curriculum versions come later.
-- Status: draft → active → closed to new intake → retired. A draft that never went
-- active can be deleted (nothing points at it yet); every other programme is kept,
-- because students, fee structures and results point at it, and its code stays reserved.
create table programmes (
  id                   uuid not null,
  tenant_id            uuid not null,
  department_id        uuid not null,             -- owning department (org_units)
  code                 text not null,
  name_en              text not null,
  name_fr              text not null,
  cycle                text not null check (cycle in ('licence', 'master', 'doctorat')),
  qualification_en     text not null,             -- e.g. Bachelor of Science
  qualification_fr     text not null,
  levels               int  not null check (levels between 1 and 8),
  total_credits        int  not null check (total_credits between 1 and 600),
  mode                 text not null check (mode in ('full_time', 'part_time', 'evening', 'distance')),
  min_semester_credits int check (min_semester_credits between 0 and 60),   -- null: the academic rules' default
  max_semester_credits int check (max_semester_credits between 1 and 60),
  status               text not null default 'draft' check (status in ('draft', 'active', 'closed', 'retired')),
  version              int  not null default 1,
  created_at           timestamptz not null default now(),
  updated_at           timestamptz not null default now(),
  activated_at         timestamptz,
  closed_at            timestamptz,
  retired_at           timestamptz,
  primary key (tenant_id, id),
  unique (tenant_id, code),
  check (min_semester_credits is null or max_semester_credits is null or min_semester_credits <= max_semester_credits)
);
create index programmes_department on programmes (tenant_id, department_id, code);
select enable_tenant_rls('programmes');

-- Options / specialisations, each chosen from a given level.
create table programme_options (
  tenant_id    uuid not null,
  programme_id uuid not null,
  code         text not null,
  name_en      text not null,
  name_fr      text not null,
  from_level   int  not null check (from_level between 1 and 8),
  primary key (tenant_id, programme_id, code),
  foreign key (tenant_id, programme_id) references programmes (tenant_id, id) on delete cascade
);
select enable_tenant_rls('programme_options');

-- Departments that supply courses to the programme (joint programmes: one owner, others contribute).
create table programme_contributors (
  tenant_id     uuid not null,
  programme_id  uuid not null,
  department_id uuid not null,
  primary key (tenant_id, programme_id, department_id),
  foreign key (tenant_id, programme_id) references programmes (tenant_id, id) on delete cascade
);
select enable_tenant_rls('programme_contributors');

-- +goose Down
drop table programme_contributors;
drop table programme_options;
drop table programmes;
