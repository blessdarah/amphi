-- +goose Up
-- Default grants: every table the owner creates is DML-able by the app role.
-- Global tables and audit_log revoke what the app must not have.
alter default privileges in schema public grant select, insert, update, delete on tables to unisys_app;
-- goose creates its table before this migration runs; the app's start-up check reads it.
grant select on goose_db_version to unisys_app;

-- RLS footer helper: every tenant table calls this (CI and `migrate verify` check it was applied).
-- +goose StatementBegin
create function enable_tenant_rls(tbl regclass) returns void language plpgsql as $$
begin
  execute format('alter table %s enable row level security', tbl);
  execute format('alter table %s force row level security', tbl);
  execute format($p$create policy tenant_isolation on %s
                   using (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)
                   with check (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)$p$, tbl);
end $$;
-- +goose StatementEnd

-- Global tables: no tenant_id, no RLS.
create table tenants (
  id             uuid primary key,
  slug           text not null unique,
  name_en        text not null,
  name_fr        text not null,
  kind           text not null check (kind in ('university', 'affiliated_institute')),
  status         text not null check (status in ('onboarding', 'active', 'suspended', 'offboarded')),
  default_locale text not null default 'en' check (default_locale in ('en', 'fr')),
  time_zone      text not null default 'Africa/Douala',
  cell           text not null default 'pool-1',
  created_at     timestamptz not null default now()
);

create table tenant_domains (
  domain    text primary key,
  tenant_id uuid not null references tenants (id),
  kind      text not null check (kind in ('primary', 'custom', 'verify'))
);

create table tenant_supervisions (
  parent_tenant_id uuid not null references tenants (id),
  child_tenant_id  uuid not null references tenants (id),
  scope            text not null,
  valid_from       timestamptz not null,
  valid_to         timestamptz,
  primary key (parent_tenant_id, child_tenant_id, scope, valid_from)
);

-- The narrow view the resolver reads.
create view tenant_lookup as
  select d.domain, t.id, t.slug, t.default_locale, t.time_zone, t.status
  from tenant_domains d join tenants t on t.id = d.tenant_id;

revoke all on tenants, tenant_domains, tenant_supervisions from unisys_app;
grant select on tenant_lookup, tenant_supervisions to unisys_app;
grant select on tenants, tenant_domains, tenant_supervisions, tenant_lookup to unisys_platform;

-- +goose Down
drop view tenant_lookup;
drop table tenant_supervisions, tenant_domains, tenants;
drop function enable_tenant_rls(regclass);
alter default privileges in schema public revoke select, insert, update, delete on tables from unisys_app;
