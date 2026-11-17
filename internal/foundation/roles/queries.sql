-- name: InsertAssignment :exec
insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, valid_to,
                              granted_by, acting, reason, version, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: GetAssignment :one
select * from role_assignments where tenant_id = $1 and id = $2;

-- name: GetAssignmentForUpdate :one
select * from role_assignments where tenant_id = $1 and id = $2 for update;

-- name: ListAssignments :many
-- state: scheduled | active | expired | revoked | current (scheduled or active), as of sqlc.arg(at)
-- (the api's clock, which also stamps the assignments). Newest first.
select * from role_assignments
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(user_id)::uuid is null or user_id = sqlc.narg(user_id))
  and (sqlc.narg(role)::text is null or role = sqlc.narg(role))
  and (sqlc.narg(scope_id)::uuid is null or scope_id = sqlc.narg(scope_id))
  and (sqlc.narg(state)::text is null
       or (sqlc.narg(state) = 'revoked' and revoked_at is not null)
       or (revoked_at is null and (
              (sqlc.narg(state) = 'scheduled' and valid_from > sqlc.arg(at)::timestamptz)
           or (sqlc.narg(state) = 'active' and valid_from <= sqlc.arg(at)::timestamptz and (valid_to is null or valid_to > sqlc.arg(at)::timestamptz))
           or (sqlc.narg(state) = 'expired' and valid_to <= sqlc.arg(at)::timestamptz)
           or (sqlc.narg(state) = 'current' and (valid_to is null or valid_to > sqlc.arg(at)::timestamptz)))))
  and (sqlc.narg(before)::uuid is null or id < sqlc.narg(before))
order by id desc
limit sqlc.arg(row_limit);

-- name: UpdateAssignment :execrows
update role_assignments set
  valid_to = $3, reason = $4, revoked_at = $5, revoked_by = $6, revoke_reason = $7, version = $8
where tenant_id = $1 and id = $2 and version = $8 - 1;

-- name: CountCurrentHolders :one
-- Other people who hold the role at sqlc.arg(at) (not revoked, started, not ended).
select count(*)::int from role_assignments
where tenant_id = sqlc.arg(tenant_id) and role = sqlc.arg(role) and id <> sqlc.arg(id) and revoked_at is null
  and valid_from <= sqlc.arg(at)::timestamptz and (valid_to is null or valid_to > sqlc.arg(at)::timestamptz);

-- name: OverlappingAssignment :one
-- Does the user already hold this role over this scope for part of the period?
select exists (
  select 1 from role_assignments
  where tenant_id = sqlc.arg(tenant_id) and user_id = sqlc.arg(user_id) and role = sqlc.arg(role)
    and scope_type = sqlc.arg(scope_type) and scope_id is not distinct from sqlc.narg(scope_id)
    and revoked_at is null
    and (valid_to is null or valid_to > sqlc.arg(valid_from))
    and (sqlc.narg(valid_to)::timestamptz is null or valid_from < sqlc.narg(valid_to))
);

-- name: GetUser :one
select u.id, u.person_id, u.status, p.given_names, p.family_name
from users u join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
where u.tenant_id = $1 and u.id = $2;

-- name: ListUsers :many
-- People with an account, for choosing whom to appoint. q matches either name.
select u.id, u.person_id, u.status, p.given_names, p.family_name
from users u join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
where u.tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(q)::text is null
       or p.given_names ilike '%' || sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after)::uuid is null or u.id > sqlc.narg(after))
order by u.id
limit sqlc.arg(row_limit);
