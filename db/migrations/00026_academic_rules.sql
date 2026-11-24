-- +goose Up
-- A-08 academic rules (Admin Flows A-08, Paper P1-08, BR-ASSESS-001, 003 to 006): the grade
-- scale, the CA / exam weights, the pass mark and compensation, GPA and standing, and resits.
-- The registrar drafts a change and the Vice-Chancellor approves it; it applies from an
-- academic year, so published results never change. A row with no faculty is a university-wide
-- version holding every section; a row with a faculty overrides some sections for that faculty
-- only (weights, pass and compensation, resits).
-- In force / superseded / scheduled are not stored: they follow from from_year and today's year.

create table academic_rule_versions (
  id          uuid not null,
  tenant_id   uuid not null,
  faculty_id  uuid,                  -- null: university-wide; else that faculty's override
  number      int,                   -- set on approval: v4 (university), or the university version an override sits on
  minor       int,                   -- set on approval: 0 for university versions, .1, .2 … for overrides
  from_year   int  not null check (from_year between 2000 and 2100), -- 2027 = 2027/28
  status      text not null check (status in ('draft', 'pending', 'approved', 'rejected')),
  rules       jsonb not null,        -- the sections this version sets (rules.Rules)
  origin      text not null check (origin in ('blank', 'defaults', 'copy')),
  copied_from uuid,
  reason      text not null default '', -- why, for the Vice-Chancellor (given on submit)
  proposed_by uuid,
  proposed_at timestamptz,
  decided_by  uuid,                  -- null with decided_at set: approved at once while onboarding
  decided_at  timestamptz,
  comment     text not null default '', -- the Vice-Chancellor's, on approval or rejection
  version     int  not null default 1,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, faculty_id) references org_units (tenant_id, id),
  unique (tenant_id, number, minor),
  check ((status = 'approved') = (number is not null and minor is not null)),
  check (faculty_id is not null or minor is null or minor = 0)
);
-- One open change (draft or waiting for approval) per scope at a time.
create unique index academic_rule_versions_open on academic_rule_versions
  (tenant_id, coalesce(faculty_id, '00000000-0000-0000-0000-000000000000'::uuid)) where status in ('draft', 'pending');
-- One approved version per scope and academic year.
create unique index academic_rule_versions_year on academic_rule_versions
  (tenant_id, coalesce(faculty_id, '00000000-0000-0000-0000-000000000000'::uuid), from_year) where status = 'approved';
select enable_tenant_rls('academic_rule_versions');

-- +goose Down
drop table academic_rule_versions;
