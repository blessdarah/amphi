-- +goose Up
-- A-03 faculties and departments (Paper P0-03): what the structure pages need beyond 00007/00008.

-- A unit's founding date and the colour it carries on lists and the org chart (one of the
-- design system's eight category colours).
alter table org_units
  add column established_on date,
  add column colour text check (colour in ('blue', 'sun', 'peach', 'sage', 'lilac', 'teal', 'rose', 'stone'));

-- Appointing a head once the school is live: the registrar proposes, the Dean (for a head of
-- department) or the Vice-Chancellor (for a Dean) confirms. Confirming creates the role
-- assignment; this row keeps the decision and points at it. Rows are never deleted.
-- States: pending → confirmed | declined | withdrawn.
create table head_appointments (
  id              uuid not null,
  tenant_id       uuid not null,
  unit_id         uuid not null,                 -- the faculty, school or department
  role            text not null check (role in ('dean', 'hod')),
  user_id         uuid not null,                 -- who is appointed
  valid_from      timestamptz not null,
  valid_to        timestamptz,                   -- end of the term; null: until ended
  reason          text not null default '' check (length(reason) <= 500),
  status          text not null default 'pending' check (status in ('pending', 'confirmed', 'declined', 'withdrawn')),
  proposed_by     uuid not null,
  decided_by      uuid,
  decided_at      timestamptz,
  decision_reason text not null default '' check (length(decision_reason) <= 500),
  assignment_id   uuid,                          -- the role assignment, once confirmed
  version         int not null default 1,
  created_at      timestamptz not null,
  updated_at      timestamptz not null,
  primary key (tenant_id, id),
  foreign key (tenant_id, unit_id) references org_units (tenant_id, id),
  check (valid_to is null or valid_to > valid_from),
  check ((status = 'confirmed') = (assignment_id is not null))
);
-- One appointment waiting per post.
create unique index head_appointments_one_pending on head_appointments (tenant_id, unit_id, role) where status = 'pending';
create index head_appointments_unit on head_appointments (tenant_id, unit_id, created_at desc);
select enable_tenant_rls('head_appointments');

-- +goose Down
drop table head_appointments;
alter table org_units drop column colour, drop column established_on;
