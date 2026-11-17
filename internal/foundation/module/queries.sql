-- The modules live on the global tenants row, read through current_tenant_profile() (00009) and
-- changed through set_current_tenant_module (00015): both act only on the tenant in app.tenant_id.

-- name: GetModules :one
select licensed_modules, enabled_modules, modules_version from current_tenant_profile();

-- name: SetEnabled :one
-- The new modules_version, or 0 when nothing changed.
select coalesce(set_current_tenant_module(sqlc.arg(module)::text, sqlc.arg(enabled)::boolean), 0)::int as version;

-- name: LockModules :exec
-- Serialises module switches within a school, so two at once can't break a dependency.
select pg_advisory_xact_lock(hashtextextended('modules:' || sqlc.arg(tenant_id)::uuid::text, 0));
