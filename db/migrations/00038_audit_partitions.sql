-- +goose Up
-- The audit log split by month (Setup → Audit log, A-24). Every module still writes to
-- audit_log inside its own transaction; Postgres puts each row in its month's partition, and a
-- query with a date range reads only the months it covers. Old months are copied to object
-- storage by the worker (audit_archives records each copy) and dropped by an operator with
-- `migrate audit-prune`, which checks the copy first: the app itself can still never update or
-- delete an entry. audit_digests chains a hash of each school's entries day by day, so a
-- rewrite of the history is detectable.

-- +goose StatementBegin
-- audit_log_partition creates one month's partition, with the tenant policy and no rights for the
-- app (rows reach it through audit_log). False when it already exists.
create function audit_log_partition(m date) returns boolean
language plpgsql security definer set search_path = public as $$
declare
  lo   date := date_trunc('month', m)::date;
  hi   date := (date_trunc('month', m) + interval '1 month')::date;
  name text := format('audit_log_y%sm%s', to_char(lo, 'YYYY'), to_char(lo, 'MM'));
begin
  if to_regclass(name) is not null then
    return false;
  end if;
  -- Bounds are UTC midnights written with their offset, whatever the session's TimeZone: the
  -- archive and audit-prune count months in UTC, so a partition must hold exactly that month.
  execute format('create table %I partition of audit_log for values from (%L) to (%L)', name,
                 to_char(lo, 'YYYY-MM-DD') || ' 00:00:00+00', to_char(hi, 'YYYY-MM-DD') || ' 00:00:00+00');
  perform enable_tenant_rls(name::regclass);
  execute format('revoke all on %I from unisys_app, unisys_platform', name);
  return true;
end $$;
-- +goose StatementEnd

-- +goose StatementBegin
-- audit_log_add_partitions makes sure this month and the next months_ahead have partitions; the
-- worker calls it daily. A month whose rows already sit in the default partition is skipped with a
-- warning (an operator moves them), so the call never fails the job.
create function audit_log_add_partitions(months_ahead int) returns int
language plpgsql security definer set search_path = public as $$
declare
  n int := 0;
  i int;
begin
  if months_ahead < 0 or months_ahead > 24 then
    raise exception 'audit_log_add_partitions: months_ahead must be 0 to 24';
  end if;
  for i in 0..months_ahead loop
    begin
      if audit_log_partition((date_trunc('month', now() at time zone 'UTC') + make_interval(months => i))::date) then
        n := n + 1;
      end if;
    exception when check_violation then
      raise warning 'audit_log: rows for month +% are in audit_log_default; move them into a partition by hand', i;
    end;
  end loop;
  return n;
end $$;
-- +goose StatementEnd

revoke all on function audit_log_partition(date) from public;
revoke all on function audit_log_add_partitions(int) from public;
grant execute on function audit_log_add_partitions(int) to unisys_app;

-- The old table steps aside; the owner reads every school's rows from it to move them.
alter table audit_log rename to audit_log_old;
alter index audit_log_pkey rename to audit_log_old_pkey;
alter index audit_log_entity rename to audit_log_old_entity;
alter index audit_log_recent rename to audit_log_old_recent;
alter index audit_log_actor rename to audit_log_old_actor;
alter table audit_log_old no force row level security;

create table audit_log (
  id          uuid not null,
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
  reason      text,
  ip          inet,
  user_agent  text,
  primary key (id, occurred_at)
) partition by range (occurred_at);
create index audit_log_entity on audit_log (tenant_id, entity_type, entity_id, occurred_at);
create index audit_log_recent on audit_log (tenant_id, occurred_at desc, id desc);
create index audit_log_actor on audit_log (tenant_id, actor_id, occurred_at desc);
select enable_tenant_rls('audit_log');
revoke update, delete, truncate on audit_log from unisys_app; -- append-only, as before

-- The safety net: a row for a month with no partition yet lands here.
create table audit_log_default partition of audit_log default;
select enable_tenant_rls('audit_log_default');
revoke all on audit_log_default from unisys_app, unisys_platform;

-- +goose StatementBegin
do $$
declare
  m date;
  t uuid;
begin
  for m in select generate_series(date_trunc('month', coalesce((select min(occurred_at) from audit_log_old), now()) at time zone 'UTC'),
                                  date_trunc('month', now() at time zone 'UTC') + interval '3 months', interval '1 month')::date loop
    perform audit_log_partition(m);
  end loop;
  -- One school at a time, so every row passes the tenant policy.
  for t in select distinct tenant_id from audit_log_old loop
    perform set_config('app.tenant_id', t::text, true);
    insert into audit_log (id, tenant_id, occurred_at, actor_id, actor_kind, action, entity_type, entity_id,
                           before, after, request_id, reason, ip, user_agent)
    select id, tenant_id, occurred_at, actor_id, actor_kind, action, entity_type, entity_id,
           before, after, request_id, reason, ip, user_agent
    from audit_log_old where tenant_id = t;
  end loop;
  perform set_config('app.tenant_id', '', true);
end $$;
-- +goose StatementEnd

drop table audit_log_old;

-- Each school's month copied to object storage (the worker's audit archive job). pruned_at is set
-- by `migrate audit-prune` when the month leaves the database.
create table audit_archives (
  tenant_id   uuid not null,
  month       date not null,  -- the first day of the month
  object_key  text not null,
  sha256      text not null,  -- of the gzipped file
  entries     int  not null,
  bytes       bigint not null,
  archived_at timestamptz not null default now(),
  pruned_at   timestamptz,
  primary key (tenant_id, month)
);
select enable_tenant_rls('audit_archives');
revoke update, delete, truncate on audit_archives from unisys_app;

-- A hash of each school's entries for one day, chained to the day before (the worker's digest job).
create table audit_digests (
  tenant_id  uuid not null,
  day        date not null,
  entries    int  not null,
  hash       text not null,  -- sha256(prev_hash || the day's entries), hex
  prev_hash  text not null,  -- "" for the first day
  created_at timestamptz not null default now(),
  primary key (tenant_id, day)
);
select enable_tenant_rls('audit_digests');
revoke update, delete, truncate on audit_digests from unisys_app;

-- +goose Down
drop table audit_digests, audit_archives;

create table audit_log_flat (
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
  reason      text,
  ip          inet,
  user_agent  text
);

-- +goose StatementBegin
do $$
declare
  t uuid;
begin
  for t in select id from tenants loop
    perform set_config('app.tenant_id', t::text, true);
    insert into audit_log_flat select id, tenant_id, occurred_at, actor_id, actor_kind, action, entity_type, entity_id,
      before, after, request_id, reason, ip, user_agent from audit_log where tenant_id = t;
  end loop;
  perform set_config('app.tenant_id', '', true);
end $$;
-- +goose StatementEnd

drop table audit_log;
drop function audit_log_add_partitions(int);
drop function audit_log_partition(date);
alter table audit_log_flat rename to audit_log;
alter index audit_log_flat_pkey rename to audit_log_pkey;
create index audit_log_entity on audit_log (tenant_id, entity_type, entity_id, occurred_at);
create index audit_log_recent on audit_log (tenant_id, occurred_at desc, id desc);
create index audit_log_actor on audit_log (tenant_id, actor_id, occurred_at desc);
select enable_tenant_rls('audit_log');
revoke update, delete on audit_log from unisys_app;
