-- +goose Up
-- M01 A (A-01 steps 2 and 4): campuses, the units on each campus, and the modules a school
-- has bought and switched on.

-- ---------- campuses ----------

create table campuses (
  id          uuid not null,
  tenant_id   uuid not null,
  code        text not null check (code ~ '^[A-Z][A-Z0-9]{1,9}$'),
  name_en     text not null check (length(name_en) between 1 and 200),
  name_fr     text not null check (length(name_fr) between 1 and 200),
  town        text not null check (length(town) between 1 and 100),
  time_zone   text not null,
  status      text not null check (status in ('active', 'archived')),
  version     int not null default 1,
  created_at  timestamptz not null,
  updated_at  timestamptz not null,
  archived_at timestamptz,
  primary key (tenant_id, id),
  unique (tenant_id, code) -- archived codes stay reserved
);
select enable_tenant_rls('campuses');

-- A unit (faculty, school, department, centre) is on one or more campuses (PRD Wave 0 §B).
create table unit_campuses (
  tenant_id uuid not null,
  unit_id   uuid not null,
  campus_id uuid not null,
  primary key (tenant_id, unit_id, campus_id),
  foreign key (tenant_id, unit_id) references org_units (tenant_id, id) on delete cascade,
  foreign key (tenant_id, campus_id) references campuses (tenant_id, id)
);
create index unit_campuses_campus on unit_campuses (tenant_id, campus_id);
select enable_tenant_rls('unit_campuses');

-- ---------- modules ----------

-- On the global tenants row, like the school's status: what it bought (licensed, set by us at
-- provisioning with the owner role, `devtool licence` locally) and what it has switched on
-- (enabled, set by its system administrator through set_current_tenant_module). Core modules
-- (M01–M04, M30) are never listed: they are always on. modules_version counts switches.
alter table tenants
  add column licensed_modules text[] not null default '{}',
  add column enabled_modules  text[] not null default '{}',
  add column modules_version  int not null default 0,
  add constraint tenants_enabled_modules_licensed check (enabled_modules <@ licensed_modules);

-- Schools already live keep every module on, so nothing they use disappears. A school still
-- onboarding starts with none: it is licensed at provisioning and switched on during set-up.
update tenants
set licensed_modules = array['M05','M06','M07','M08','M09','M10','M11','M12','M13','M14','M15','M16','M17','M18',
                             'M19','M20','M21','M22','M23','M24','M25','M26','M27','M28','M29'],
    enabled_modules  = array['M05','M06','M07','M08','M09','M10','M11','M12','M13','M14','M15','M16','M17','M18',
                             'M19','M20','M21','M22','M23','M24','M25','M26','M27','M28','M29']
where status <> 'onboarding';

-- Switches a licensed module on or off for the current tenant (app.tenant_id, as in 00009).
-- Returns the new modules_version, or null when nothing changed (no tenant set, not
-- licensed, or already in that state).
-- +goose StatementBegin
create function set_current_tenant_module(p_module text, p_enabled boolean)
returns int
language plpgsql volatile security definer
set search_path = pg_catalog, public, pg_temp
as $$
declare v int;
begin
  update public.tenants
  set enabled_modules = case when p_enabled
                             then array(select distinct m from unnest(enabled_modules || p_module) m order by 1)
                             else array_remove(enabled_modules, p_module) end,
      modules_version = modules_version + 1
  where id = nullif(current_setting('app.tenant_id', true), '')::uuid
    and p_module = any(licensed_modules)
    and (p_module = any(enabled_modules)) <> p_enabled
  returning modules_version into v;
  return v;
end $$;
-- +goose StatementEnd

revoke all on function set_current_tenant_module(text, boolean) from public;
grant execute on function set_current_tenant_module(text, boolean) to unisys_app;

-- The resolver also learns the enabled modules, so the API can refuse a switched-off module's
-- endpoints without another query (cached with the tenant, like its status).
create or replace view tenant_lookup as
  select d.domain, t.id, t.slug, t.default_locale, t.time_zone, t.status, t.enabled_modules as modules
  from tenant_domains d join tenants t on t.id = d.tenant_id;

-- +goose Down
drop view tenant_lookup;
create view tenant_lookup as
  select d.domain, t.id, t.slug, t.default_locale, t.time_zone, t.status
  from tenant_domains d join tenants t on t.id = d.tenant_id;
grant select on tenant_lookup to unisys_app, unisys_platform;
drop function set_current_tenant_module(text, boolean);
alter table tenants drop constraint tenants_enabled_modules_licensed,
  drop column licensed_modules, drop column enabled_modules, drop column modules_version;
drop table unit_campuses;
drop table campuses;
