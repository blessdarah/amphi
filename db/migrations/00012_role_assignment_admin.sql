-- +goose Up
-- M04 role assignments become manageable (Admin Flows A-02): role = position + scope + dates.
-- States: scheduled (valid_from ahead) → active → expired (valid_to passed) | revoked.
-- Rows are never deleted: the history of who held which role, when, is kept.
-- Revoking sets valid_to = now() as well as revoked_at, so the authorizer, which only
-- reads valid_from/valid_to, stops granting the role immediately.
alter table role_assignments
  add column version     int  not null default 1,
  add column acting      boolean not null default false,  -- standing in for someone; needs valid_to
  add column reason      text,                            -- why it was granted
  add column revoked_at  timestamptz,
  add column revoked_by  uuid,
  add column revoke_reason text,
  add constraint role_assignments_acting_ends check (not acting or valid_to is not null);
-- The (tenant_id, role, scope_type, scope_id) index for "who holds this role here" already exists (00002).

-- +goose Down
alter table role_assignments
  drop constraint role_assignments_acting_ends,
  drop column revoke_reason,
  drop column revoked_by,
  drop column revoked_at,
  drop column reason,
  drop column acting,
  drop column version;
