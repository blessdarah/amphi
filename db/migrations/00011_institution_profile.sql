-- +goose Up
-- M01 part A: the registrar and the system administrator edit the institution profile
-- (US-M01-01, 02, 04). Two homes:
--   * tenants (global, 00001) keeps the fields the platform itself needs on every request:
--     names, default language and time zone. The app role can't write tenants, so
--     update_current_tenant() below changes them for the tenant in app.tenant_id only.
--   * institution_profiles (one row per tenant, forced RLS) holds everything else. A tenant
--     has no row until its profile is first saved; reads fall back to the defaults.
-- Logo and signatories (US-M01-03) come later: the logo needs file uploads (ADR-011).

create table institution_profiles (
  id               uuid not null,          -- aggregate id for outbox events (seq = version)
  tenant_id        uuid not null,
  short_name_en    text not null default '',
  short_name_fr    text not null default '',
  acronym          text not null default '',
  address          text not null default '',
  phone            text not null default '',
  email            text not null default '',
  website          text not null default '',
  brand_colour     text not null default '' check (brand_colour = '' or brand_colour ~ '^#[0-9a-f]{6}$'),
  currency         text not null default 'XAF' check (currency in ('XAF')),
  matricule_format text not null default '',  -- '' = not set yet (BR-FND-007)
  version          int  not null default 1,
  updated_at       timestamptz not null default now(),
  updated_by       uuid,
  primary key (tenant_id),
  unique (tenant_id, id)
);
select enable_tenant_rls('institution_profiles');

-- Changes the current tenant's names, default language and time zone. Returns false when no
-- tenant is set. tenants' own checks (default_locale) still apply.
-- +goose StatementBegin
create function update_current_tenant(p_name_en text, p_name_fr text, p_default_locale text, p_time_zone text)
returns boolean
language plpgsql volatile security definer
set search_path = pg_catalog, public, pg_temp
as $$
begin
  update public.tenants
  set name_en = p_name_en, name_fr = p_name_fr, default_locale = p_default_locale, time_zone = p_time_zone
  where id = nullif(current_setting('app.tenant_id', true), '')::uuid;
  return found;
end $$;
-- +goose StatementEnd

revoke all on function update_current_tenant(text, text, text, text) from public;
grant execute on function update_current_tenant(text, text, text, text) to unisys_app;

-- +goose Down
drop function update_current_tenant(text, text, text, text);
drop table institution_profiles;
