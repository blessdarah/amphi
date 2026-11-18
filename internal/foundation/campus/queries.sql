-- name: InsertCampus :exec
insert into campuses (id, tenant_id, code, name_en, name_fr, town, time_zone, status, is_main, version, created_at, updated_at)
values (sqlc.arg(id), sqlc.arg(tenant_id), sqlc.arg(code), sqlc.arg(name_en), sqlc.arg(name_fr), sqlc.arg(town),
        sqlc.arg(time_zone), sqlc.arg(status), sqlc.arg(is_main), sqlc.arg(version), sqlc.arg(created_at), sqlc.arg(created_at));

-- name: GetCampus :one
select id, code, name_en, name_fr, town, time_zone, status, version, created_at, updated_at, archived_at, is_main,
       (select count(*) from unit_campuses u where u.tenant_id = c.tenant_id and u.campus_id = c.id)::int as units
from campuses c where c.tenant_id = sqlc.arg(tenant_id) and c.id = sqlc.arg(id);

-- name: LockCampus :exec
select 1 from campuses where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) for update;

-- name: ListCampuses :many
-- By code. status null: every campus.
select id, code, name_en, name_fr, town, time_zone, status, version, created_at, updated_at, archived_at, is_main,
       (select count(*) from unit_campuses u where u.tenant_id = c.tenant_id and u.campus_id = c.id)::int as units
from campuses c
where c.tenant_id = sqlc.arg(tenant_id) and (sqlc.narg(status)::text is null or c.status = sqlc.narg(status))
order by c.is_main desc, c.code;

-- name: UpdateCampus :execrows
-- Optimistic lock: only if the row is still at the version before this change.
update campuses
set name_en = sqlc.arg(name_en), name_fr = sqlc.arg(name_fr), town = sqlc.arg(town), time_zone = sqlc.arg(time_zone),
    status = sqlc.arg(status), archived_at = sqlc.narg(archived_at), version = sqlc.arg(version), updated_at = now()
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(version) - 1;

-- ---------- a unit's campuses ----------

-- name: UnitCampuses :many
select c.id, c.code, c.name_en, c.name_fr, c.town, c.time_zone, c.status, c.version, c.created_at, c.updated_at,
       c.archived_at, c.is_main, 0::int as units
from unit_campuses u join campuses c on c.tenant_id = u.tenant_id and c.id = u.campus_id
where u.tenant_id = sqlc.arg(tenant_id) and u.unit_id = sqlc.arg(unit_id)
order by c.code;

-- name: ClearUnitCampuses :exec
delete from unit_campuses where tenant_id = sqlc.arg(tenant_id) and unit_id = sqlc.arg(unit_id);

-- name: AddUnitCampus :exec
insert into unit_campuses (tenant_id, unit_id, campus_id) values (sqlc.arg(tenant_id), sqlc.arg(unit_id), sqlc.arg(campus_id));

-- ---------- the main campus ----------

-- name: HasMainCampus :one
select exists (select 1 from campuses where tenant_id = sqlc.arg(tenant_id) and is_main)::boolean as has;

-- name: ClearMainCampus :one
-- Returns the campus that was main (if any), version bumped.
update campuses set is_main = false, version = version + 1, updated_at = now()
where tenant_id = sqlc.arg(tenant_id) and is_main and id <> sqlc.arg(keep)
returning id;

-- name: SetMainCampus :execrows
update campuses set is_main = true, version = version + 1, updated_at = now()
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(version) and not is_main;
