-- name: InsertUnit :exec
insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id, status, version, proposed_by,
                       established_on, colour, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13);

-- name: InsertSelfClosure :exec
-- Every unit is its own ancestor at depth 0.
insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1, $2, $2, 0);

-- name: InsertAncestorClosure :exec
-- The new unit becomes a descendant of each of its parent's ancestors (the parent included).
insert into org_closure (tenant_id, ancestor_id, descendant_id, depth)
select c.tenant_id, c.ancestor_id, sqlc.arg(unit_id)::uuid, c.depth + 1
from org_closure c
where c.tenant_id = sqlc.arg(tenant_id) and c.descendant_id = sqlc.arg(parent_id)::uuid;

-- name: GetUnit :one
select * from org_units where tenant_id = $1 and id = $2;

-- name: GetUnitForUpdate :one
select * from org_units where tenant_id = $1 and id = $2 for update;

-- name: ListUnits :many
-- Keyset pagination on code. q matches a code prefix or part of either name.
select * from org_units
where tenant_id = sqlc.arg(tenant_id)
  and type = any(sqlc.arg(types)::text[])
  and (sqlc.narg(parent_id)::uuid is null or parent_id = sqlc.narg(parent_id))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(q)::text is null
       or code ilike sqlc.narg(q) || '%'
       or name_en ilike '%' || sqlc.narg(q) || '%'
       or name_fr ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after)::text is null or code > sqlc.narg(after))
order by code
limit sqlc.arg(row_limit);

-- name: UpdateUnit :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update org_units set
  name_en = $3, name_fr = $4, status = $5, archived_at = $6, decided_at = $7, version = $8, updated_at = $9,
  parent_id = $10, established_on = $11, colour = $12
where tenant_id = $1 and id = $2 and version = $8 - 1;

-- name: CountActiveChildren :one
select count(*)::int from org_units where tenant_id = $1 and parent_id = $2 and status = 'active';

-- name: ListUnitsByCodes :many
-- Units holding any of these codes (refused proposals free their code, so they are left out).
-- For share: a parent found here can't be archived until the importing transaction ends.
select * from org_units
where tenant_id = sqlc.arg(tenant_id) and code = any(sqlc.arg(codes)::text[]) and status <> 'refused'
for share;

-- name: DetachClosure :exec
-- Moving a unit, step 1: its subtree forgets every ancestor outside the subtree.
delete from org_closure c
where c.tenant_id = sqlc.arg(tenant_id)
  and c.descendant_id in (select s.descendant_id from org_closure s where s.tenant_id = sqlc.arg(tenant_id) and s.ancestor_id = sqlc.arg(unit_id)::uuid)
  and c.ancestor_id not in (select s.descendant_id from org_closure s where s.tenant_id = sqlc.arg(tenant_id) and s.ancestor_id = sqlc.arg(unit_id)::uuid);

-- name: AttachClosure :exec
-- Moving a unit, step 2: its subtree gets the new parent's ancestors (the parent included).
insert into org_closure (tenant_id, ancestor_id, descendant_id, depth)
select p.tenant_id, p.ancestor_id, s.descendant_id, p.depth + s.depth + 1
from org_closure p
join org_closure s on s.tenant_id = p.tenant_id and s.ancestor_id = sqlc.arg(unit_id)::uuid
where p.tenant_id = sqlc.arg(tenant_id) and p.descendant_id = sqlc.arg(parent_id)::uuid;

-- name: ListStructure :many
-- Every faculty, school and department for the structure pages (US-M01-10), refused
-- proposals left out; archived ones only when asked.
select * from org_units
where tenant_id = sqlc.arg(tenant_id)
  and type in ('faculty', 'school', 'department')
  and status <> 'refused'
  and (sqlc.arg(with_archived)::bool or status <> 'archived')
order by code;
