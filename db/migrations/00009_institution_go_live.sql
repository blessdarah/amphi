-- +goose Up
-- M01 part A: an institution reads its own profile and goes live (onboarding → active).
-- tenants is a global table the app role can't touch (00001), so these two SECURITY DEFINER
-- functions, owned by the migration role, are the only way in. Each acts only on the tenant
-- in app.tenant_id (set by database.Tx / ReadTx), so a school can read or change only itself.
-- Without a tenant set they see nothing and change nothing.

-- At most one row. setof tenants (rather than returns table) lets sqlc know the columns.

-- +goose StatementBegin
create function current_tenant_profile()
returns setof tenants
language sql stable security definer
set search_path = pg_catalog, public, pg_temp
as $$
  select t.* from public.tenants t
  where t.id = nullif(current_setting('app.tenant_id', true), '')::uuid
$$;
-- +goose StatementEnd

-- Flips the current tenant from onboarding to active. Returns false when nothing changed
-- (no tenant set, or it is not onboarding), so a second call can't do anything.
-- +goose StatementBegin
create function activate_current_tenant()
returns boolean
language plpgsql volatile security definer
set search_path = pg_catalog, public, pg_temp
as $$
begin
  update public.tenants set status = 'active'
  where id = nullif(current_setting('app.tenant_id', true), '')::uuid
    and status = 'onboarding';
  return found;
end $$;
-- +goose StatementEnd

-- Functions are executable by PUBLIC by default: only the app role may call these.
revoke all on function current_tenant_profile(), activate_current_tenant() from public;
grant execute on function current_tenant_profile(), activate_current_tenant() to unisys_app;

-- +goose Down
drop function activate_current_tenant();
drop function current_tenant_profile();
