-- name: InsertPerson :exec
insert into persons (id, tenant_id, family_name, given_names, created_at) values ($1, $2, $3, $4, $5);

-- name: InsertUser :exec
insert into users (id, tenant_id, person_id, oidc_subject, locale, status, version, invited_at, invite_expires_at, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: InsertStaffMember :exec
insert into staff_members (tenant_id, person_id, staff_number, contract, email, phone, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $7);

-- name: GetMember :one
select u.id as user_id, u.person_id, u.oidc_subject, u.locale, u.status, u.version, u.invited_at, u.invite_expires_at,
       u.activated_at, u.deactivated_at, u.created_at, u.last_sign_in_at, p.given_names, p.family_name,
       s.staff_number, s.contract, s.email, s.phone
from users u
join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
join staff_members s on s.tenant_id = u.tenant_id and s.person_id = u.person_id
where u.tenant_id = $1 and u.id = $2;

-- name: LockUser :exec
select 1 from users where tenant_id = $1 and id = $2 for update;

-- name: ListMembers :many
-- Ordered by family name, then given names, then id. after_* is the last row of the previous page.
select u.id as user_id, u.person_id, u.oidc_subject, u.locale, u.status, u.version, u.invited_at, u.invite_expires_at,
       u.activated_at, u.deactivated_at, u.created_at, u.last_sign_in_at, p.given_names, p.family_name,
       s.staff_number, s.contract, s.email, s.phone
from users u
join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
join staff_members s on s.tenant_id = u.tenant_id and s.person_id = u.person_id
where u.tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(status)::text is null or u.status = sqlc.narg(status))
  and (sqlc.narg(contract)::text is null or s.contract = sqlc.narg(contract))
  and (sqlc.narg(q)::text is null
       or p.given_names ilike '%' || sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%'
       or s.staff_number ilike sqlc.narg(q) || '%'
       or s.email ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after_id)::uuid is null
       or (p.family_name, p.given_names, u.id) > (sqlc.narg(after_family)::text, sqlc.narg(after_given)::text, sqlc.narg(after_id)::uuid))
order by p.family_name, p.given_names, u.id
limit sqlc.arg(row_limit);

-- name: UpdateUser :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update users set locale = $3, status = $4, invite_expires_at = $5, activated_at = $6, deactivated_at = $7, version = $8
where tenant_id = $1 and id = $2 and version = $8 - 1;

-- name: UpdatePerson :exec
update persons set given_names = $3, family_name = $4 where tenant_id = $1 and id = $2;

-- name: UpdateStaffMember :exec
update staff_members set staff_number = $3, contract = $4, email = $5, phone = $6, updated_at = now()
where tenant_id = $1 and person_id = $2;

-- name: StaffNumberTaken :one
select exists (select 1 from staff_members where tenant_id = $1 and staff_number = $2 and person_id <> $3);

-- name: EmailTaken :one
select exists (select 1 from staff_members where tenant_id = $1 and lower(email) = lower(sqlc.arg(email)::text) and person_id <> sqlc.arg(person_id));

-- name: StaffNames :many
-- The names of the staff members among these people (lecturers on offerings, M07).
select p.id, p.given_names, p.family_name
from staff_members m join persons p on p.tenant_id = m.tenant_id and p.id = m.person_id
where m.tenant_id = $1 and m.person_id = any(sqlc.arg(people)::uuid[]);
