-- +goose Up
-- Shared plumbing tables: idempotency, access, outbox, audit (LLD Platform §1, LLD Access §1–3).

create table idempotency_keys (
  tenant_id     uuid not null,
  key           text not null,
  user_id       uuid not null,
  request_hash  bytea not null,
  status_code   int,
  response_body jsonb,
  created_at    timestamptz not null default now(),
  primary key (tenant_id, key)
);
select enable_tenant_rls('idempotency_keys');

create table role_assignments (
  id         uuid primary key,
  tenant_id  uuid not null,
  user_id    uuid not null,
  role       text not null,
  scope_type text not null check (scope_type in
               ('institution', 'faculty', 'department', 'level', 'course', 'offering',
                'relationship', 'session', 'office', 'hall', 'clinic', 'self')),
  scope_id   uuid,
  valid_from timestamptz not null,
  valid_to   timestamptz,
  granted_by uuid not null,
  created_at timestamptz not null default now()
);
create index role_assignments_active on role_assignments (tenant_id, user_id) where valid_to is null;
create index role_assignments_scope on role_assignments (tenant_id, role, scope_type, scope_id);
select enable_tenant_rls('role_assignments');

create table org_closure (
  tenant_id     uuid not null,
  ancestor_id   uuid not null,
  descendant_id uuid not null,
  depth         int  not null,
  primary key (tenant_id, ancestor_id, descendant_id)
);
select enable_tenant_rls('org_closure');

create table outbox_events (
  id            uuid primary key,
  tenant_id     uuid not null,
  type          text not null,
  aggregate_id  uuid not null,
  aggregate_seq bigint not null,
  payload       jsonb not null,
  occurred_at   timestamptz not null,
  delivered_at  timestamptz,
  attempts      int not null default 0,
  last_error    text,
  dead_lettered boolean not null default false,
  unique (tenant_id, aggregate_id, aggregate_seq)
);
create index outbox_pending on outbox_events (occurred_at) where delivered_at is null;
select enable_tenant_rls('outbox_events');
-- The dispatcher reads across tenants as unisys_platform, then handles each event in its own tenant.
create policy platform_read on outbox_events for select to unisys_platform using (true);
grant select on outbox_events to unisys_platform;

-- +goose StatementBegin
create function outbox_notify() returns trigger language plpgsql as $$
begin
  perform pg_notify('outbox', '');
  return null;
end $$;
-- +goose StatementEnd
create trigger outbox_notify after insert on outbox_events
  for each statement execute function outbox_notify();

create table inbox_handled (
  tenant_id  uuid not null,
  event_id   uuid not null,
  subscriber text not null,
  handled_at timestamptz not null default now(),
  primary key (tenant_id, event_id, subscriber)
);
select enable_tenant_rls('inbox_handled');

create table audit_log (
  id          uuid primary key,
  tenant_id   uuid not null,
  occurred_at timestamptz not null default now(),
  actor_id    uuid,
  actor_kind  text not null check (actor_kind in ('user', 'system', 'job')),
  action      text not null,
  entity_type text not null,
  entity_id   uuid not null,
  before      jsonb,
  after       jsonb,
  request_id  text,
  reason      text
);
create index audit_log_entity on audit_log (tenant_id, entity_type, entity_id, occurred_at);
select enable_tenant_rls('audit_log');
revoke update, delete on audit_log from unisys_app; -- append-only

-- +goose Down
drop table audit_log, inbox_handled;
drop trigger outbox_notify on outbox_events;
drop function outbox_notify();
drop table outbox_events, org_closure, role_assignments, idempotency_keys;
