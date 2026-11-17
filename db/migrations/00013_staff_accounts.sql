-- +goose Up
-- Staff accounts (Admin Flows A-04, ADR-006): invite → active → suspended → deactivated.
-- One person, one account per school (ADR-006); a re-hire reactivates the old account.
-- Sign-in stays with the OIDC provider: users.oidc_subject is the provider's user id,
-- set when the invite creates the login. Passwords never reach this database.

-- Account states. 'disabled' (never used by the app) becomes 'deactivated'. Forced RLS hides
-- every row from the migration role, so it is lifted for the one update.
alter table users drop constraint users_status_check;
alter table users no force row level security;
update users set status = 'deactivated' where status = 'disabled';
alter table users force row level security;
alter table users add constraint users_status_check
  check (status in ('invited', 'active', 'suspended', 'deactivated'));
alter table users
  add column version           int not null default 1,
  add column invited_at        timestamptz,
  add column invite_expires_at timestamptz,
  add column activated_at      timestamptz,
  add column deactivated_at    timestamptz;

-- A staff member's date of birth isn't needed to give them an account.
alter table persons alter column date_of_birth drop not null;

-- What makes a person staff: staff number, contract and how to reach them.
create table staff_members (
  tenant_id     uuid not null,
  person_id     uuid not null,
  staff_number  text not null,
  contract      text not null check (contract in ('permanent', 'part_time', 'visiting')),
  email         text not null,
  phone         text not null default '',
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  primary key (tenant_id, person_id),
  unique (tenant_id, staff_number),
  foreign key (tenant_id, person_id) references persons (tenant_id, id)
);
create unique index staff_members_email on staff_members (tenant_id, lower(email));
select enable_tenant_rls('staff_members');

-- +goose Down
drop table staff_members;
alter table users
  drop column deactivated_at,
  drop column activated_at,
  drop column invite_expires_at,
  drop column invited_at,
  drop column version;
alter table users drop constraint users_status_check;
alter table users no force row level security;
update users set status = 'disabled' where status in ('suspended', 'deactivated');
update users set status = 'active' where status = 'invited';
alter table users force row level security;
alter table users add constraint users_status_check check (status in ('active', 'disabled'));
-- persons.date_of_birth stays nullable: rows created since may have none.
