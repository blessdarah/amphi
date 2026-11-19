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

-- ---------- read model for the web app (who holds what, by name) ----------

-- name: ListHolders :many
-- Like ListAssignments, with the holder's name, the unit's code and names, and who granted
-- and revoked it. roles: only these roles (null: any). Latest change (granted or ended) first.
select sqlc.embed(a),
       p.given_names, p.family_name,
       coalesce(o.code, '')::text    as unit_code,
       coalesce(o.type, '')::text    as unit_type,
       coalesce(o.name_en, '')::text as unit_name_en,
       coalesce(o.name_fr, '')::text as unit_name_fr,
       coalesce(gp.given_names || ' ' || gp.family_name, '')::text as granted_by_name,
       coalesce(rp.given_names || ' ' || rp.family_name, '')::text as revoked_by_name
from role_assignments a
join users u on u.tenant_id = a.tenant_id and u.id = a.user_id
join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
left join org_units o on o.tenant_id = a.tenant_id and o.id = a.scope_id
left join users gu on gu.tenant_id = a.tenant_id and gu.id = a.granted_by
left join persons gp on gp.tenant_id = gu.tenant_id and gp.id = gu.person_id
left join users ru on ru.tenant_id = a.tenant_id and ru.id = a.revoked_by
left join persons rp on rp.tenant_id = ru.tenant_id and rp.id = ru.person_id
where a.tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(user_id)::uuid is null or a.user_id = sqlc.narg(user_id))
  and (sqlc.narg(role)::text is null or a.role = sqlc.narg(role))
  and (sqlc.narg(scope_id)::uuid is null or a.scope_id = sqlc.narg(scope_id))
  and (sqlc.narg(roles)::text[] is null or a.role = any(sqlc.narg(roles)::text[]))
  and (sqlc.narg(state)::text is null
       or (sqlc.narg(state) = 'revoked' and a.revoked_at is not null)
       or (a.revoked_at is null and (
              (sqlc.narg(state) = 'scheduled' and a.valid_from > sqlc.arg(at)::timestamptz)
           or (sqlc.narg(state) = 'active' and a.valid_from <= sqlc.arg(at)::timestamptz and (a.valid_to is null or a.valid_to > sqlc.arg(at)::timestamptz))
           or (sqlc.narg(state) = 'expired' and a.valid_to <= sqlc.arg(at)::timestamptz)
           or (sqlc.narg(state) = 'current' and (a.valid_to is null or a.valid_to > sqlc.arg(at)::timestamptz)))))
order by greatest(a.created_at, coalesce(a.revoked_at, a.created_at)) desc, a.id desc
limit sqlc.arg(row_limit);

-- name: RoleHolderCounts :many
-- People holding each role now (started, not ended, not revoked).
select role, count(distinct user_id)::int as holders
from role_assignments
where tenant_id = sqlc.arg(tenant_id) and revoked_at is null
  and valid_from <= sqlc.arg(at)::timestamptz and (valid_to is null or valid_to > sqlc.arg(at)::timestamptz)
group by role;

-- name: RoleLastChanges :many
-- The latest grant or revoke of each role, and who made it.
select distinct on (c.role) c.role::text as role, c.changed_at::timestamptz as changed_at,
       coalesce(p.given_names || ' ' || p.family_name, '')::text as by_name
from (select g.tenant_id, g.role, g.created_at as changed_at, g.granted_by as by_user
      from role_assignments g where g.tenant_id = sqlc.arg(tenant_id)
      union all
      select r.tenant_id, r.role, r.revoked_at, r.revoked_by
      from role_assignments r where r.tenant_id = sqlc.arg(tenant_id) and r.revoked_at is not null) c
left join users u on u.tenant_id = c.tenant_id and u.id = c.by_user
left join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
order by c.role, c.changed_at desc;

-- ---------- head appointments (A-03): registrar proposes, Dean or VC confirms ----------

-- name: InsertAppointment :exec
insert into head_appointments (id, tenant_id, unit_id, role, user_id, valid_from, valid_to, reason, status,
                               proposed_by, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12);

-- name: GetAppointment :one
select * from head_appointments where tenant_id = $1 and id = $2;

-- name: GetAppointmentForUpdate :one
select * from head_appointments where tenant_id = $1 and id = $2 for update;

-- name: UpdateAppointment :execrows
update head_appointments set
  status = $3, decided_by = $4, decided_at = $5, decision_reason = $6, assignment_id = $7, valid_from = $8,
  version = $9, updated_at = $10
where tenant_id = $1 and id = $2 and version = $9 - 1;

-- name: ListAppointments :many
-- Newest first. unit and status narrow it (null: any).
select a.*, p.given_names, p.family_name
from head_appointments a
join users u on u.tenant_id = a.tenant_id and u.id = a.user_id
join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
where a.tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(unit_id)::uuid is null or a.unit_id = sqlc.narg(unit_id))
  and (sqlc.narg(status)::text is null or a.status = sqlc.narg(status))
order by a.created_at desc, a.id desc
limit sqlc.arg(row_limit);

-- name: PostTaken :one
-- Does anyone hold this role over this unit for part of the period?
select exists (
  select 1 from role_assignments
  where tenant_id = sqlc.arg(tenant_id) and role = sqlc.arg(role) and scope_id = sqlc.arg(scope_id)::uuid
    and revoked_at is null
    and (valid_to is null or valid_to > sqlc.arg(valid_from))
    and (sqlc.narg(valid_to)::timestamptz is null or valid_from < sqlc.narg(valid_to))
);

-- name: CurrentHeads :many
-- Who is Dean of each faculty or school and head of each department at sqlc.arg(at).
-- The longest-serving first, should two overlap.
select a.scope_id::uuid as unit_id, a.user_id, a.valid_from, a.valid_to, p.given_names, p.family_name
from role_assignments a
join users u on u.tenant_id = a.tenant_id and u.id = a.user_id
join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
where a.tenant_id = sqlc.arg(tenant_id) and a.role in ('dean', 'hod') and a.scope_id is not null
  and a.revoked_at is null
  and a.valid_from <= sqlc.arg(at)::timestamptz and (a.valid_to is null or a.valid_to > sqlc.arg(at)::timestamptz)
order by a.valid_from desc;
