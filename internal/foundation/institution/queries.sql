-- Both functions act only on the tenant in app.tenant_id (migration 00009): tenants is a
-- global table the app role can't read or write directly.

-- name: GetCurrentProfile :one
select id, slug, name_en, name_fr, kind, status, default_locale, time_zone, created_at
from current_tenant_profile();

-- name: ActivateCurrent :one
select activate_current_tenant()::boolean as changed;
