-- name: ListActiveHolds :many
select * from holds
where tenant_id = $1 and student_id = $2 and status = 'active'
order by placed_at, id;

-- name: ListStudentHolds :many
-- A student's holds, active first, then lifted ones newest first.
select * from holds
where tenant_id = $1 and student_id = $2
order by status = 'lifted', coalesce(lifted_at, placed_at) desc, id;

-- name: GetHold :one
select * from holds where tenant_id = $1 and id = $2;

-- name: GetHoldForUpdate :one
select * from holds where tenant_id = $1 and id = $2 for update;

-- name: ActiveHoldFromSource :one
select * from holds
where tenant_id = $1 and student_id = $2 and kind = $3 and source_type = $4 and source_ref = $5 and status = 'active'
for update;

-- name: ListActiveFromSource :many
select * from holds
where tenant_id = $1 and student_id = $2 and status = 'active' and source_type = 'invoice_instalment'
  and source_ref like sqlc.arg(source_prefix)::text || ':%'
for update;

-- name: ListActiveFeeHolds :many
-- Every active system fee hold, for the reconcile job.
select * from holds
where tenant_id = $1 and status = 'active' and kind = 'fee' and source_type = 'invoice_instalment'
order by placed_at, id;

-- name: InsertHold :execrows
-- 0 rows: the same (student, kind, source) already has an active hold (idempotent place).
insert into holds (id, tenant_id, student_id, kind, blocks, source_type, source_ref, reason, note, placed_by,
  lift_roles, status, placed_at, until, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'active', $12, $13, 1)
on conflict (tenant_id, student_id, kind, source_type, source_ref) where status = 'active' do nothing;

-- name: LiftHoldVersioned :execrows
update holds set status = 'lifted', lifted_at = $3, lifted_by = $4, lift_reason = $5, version = sqlc.arg(version)::int + 1
where tenant_id = $1 and id = $2 and status = 'active' and version = sqlc.arg(version)::int;

-- name: ExpiredHolds :many
select id from holds
where tenant_id = $1 and status = 'active' and until is not null and until < sqlc.arg(today)::date
order by until, id;

-- name: ListHolds :many
-- The staff list, before the student filters (faculty, programme, search) the service applies.
select * from holds
where tenant_id = $1
  and (sqlc.narg(kind)::text is null or kind = sqlc.narg(kind)::text)
  and (sqlc.narg(block)::text is null or sqlc.narg(block)::text = any(blocks))
  and (sqlc.narg(by_system)::bool is null or (placed_by is null) = sqlc.narg(by_system)::bool)
  and (sqlc.narg(student_ids)::uuid[] is null or student_id = any(sqlc.narg(student_ids)::uuid[]))
order by status = 'lifted', coalesce(lifted_at, placed_at) desc, id
limit sqlc.arg(row_limit);
