-- The tenant functions act only on the tenant in app.tenant_id (migrations 00009, 00011):
-- tenants is a global table the app role can't read or write directly.

-- name: GetCurrentProfile :one
-- The tenant's own record plus its profile row, which doesn't exist until the first save
-- (profile_version 0, defaults for the rest).
select t.id, t.slug, t.name_en, t.name_fr, t.kind, t.status, t.default_locale, t.time_zone, t.created_at,
       p.id as profile_id,
       coalesce(p.short_name_en, '')::text    as short_name_en,
       coalesce(p.short_name_fr, '')::text    as short_name_fr,
       coalesce(p.acronym, '')::text          as acronym,
       coalesce(p.address, '')::text          as address,
       coalesce(p.phone, '')::text            as phone,
       coalesce(p.email, '')::text            as email,
       coalesce(p.website, '')::text          as website,
       coalesce(p.brand_colour, '')::text     as brand_colour,
       coalesce(p.currency, 'XAF')::text      as currency,
       coalesce(p.matricule_format, '')::text as matricule_format,
       coalesce(p.version, 0)::int            as profile_version,
       p.updated_at                           as profile_updated_at
from current_tenant_profile() t
left join institution_profiles p on p.tenant_id = t.id;

-- name: ActivateCurrent :one
select activate_current_tenant()::boolean as changed;

-- name: UpdateCurrentTenant :one
select update_current_tenant(@name_en::text, @name_fr::text, @default_locale::text, @time_zone::text)::boolean as changed;

-- name: SaveProfile :execrows
-- Insert on the first save (old_version 0, new_version 1), otherwise update only if nobody saved in
-- between. A first save racing another first save finds version 1 ≠ 0 and changes nothing.
insert into institution_profiles (id, tenant_id, short_name_en, short_name_fr, acronym, address, phone, email,
                                  website, brand_colour, currency, matricule_format, version, updated_at, updated_by)
values (@id, @tenant_id, @short_name_en, @short_name_fr, @acronym, @address, @phone, @email,
        @website, @brand_colour, @currency, @matricule_format, @new_version::int, @updated_at, @updated_by)
on conflict (tenant_id) do update
set short_name_en = excluded.short_name_en, short_name_fr = excluded.short_name_fr, acronym = excluded.acronym,
    address = excluded.address, phone = excluded.phone, email = excluded.email, website = excluded.website,
    brand_colour = excluded.brand_colour, currency = excluded.currency, matricule_format = excluded.matricule_format,
    version = excluded.version, updated_at = excluded.updated_at, updated_by = excluded.updated_by
where institution_profiles.tenant_id = @tenant_id and institution_profiles.version = @old_version::int;
