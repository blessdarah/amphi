-- name: InsertUnit :exec
insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id, status, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10);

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
  and type = sqlc.arg(type)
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
  name_en = $3, name_fr = $4, status = $5, archived_at = $6, version = $7, updated_at = $8
where tenant_id = $1 and id = $2 and version = $7 - 1;
