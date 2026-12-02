-- ---------- categories ----------

-- name: InsertCategory :exec
insert into helpdesk_categories (id, tenant_id, name_en, name_fr, office, handler_role, head_role, scope, target_days, reopen_days,
  gate, position, active, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: GetCategory :one
select * from helpdesk_categories where tenant_id = $1 and id = $2;

-- name: GetCategoryForUpdate :one
select * from helpdesk_categories where tenant_id = $1 and id = $2 for update;

-- name: ListCategories :many
select * from helpdesk_categories
where tenant_id = $1 and (not sqlc.arg(active_only)::boolean or active)
order by active desc, position, name_en;

-- name: UpdateCategory :execrows
update helpdesk_categories set name_en = $3, name_fr = $4, office = $5, handler_role = $6, head_role = $7, scope = $8,
  target_days = $9, reopen_days = $10, gate = $11, position = $12, active = $13, updated_at = $14, version = version + 1
where tenant_id = $1 and id = $2 and version = $15;

-- ---------- requests ----------

-- name: InsertRequest :exec
insert into helpdesk_requests (id, tenant_id, reference, student_id, category_id, subject, faculty_id, department_id, status, owner_id,
  context, raised_by, raised_at, target_at, paused_at, first_reply_at, resolved_at, closed_at, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: GetRequest :one
select * from helpdesk_requests where tenant_id = $1 and id = $2;

-- name: GetRequestForUpdate :one
select * from helpdesk_requests where tenant_id = $1 and id = $2 for update;

-- name: ListRequests :many
select * from helpdesk_requests
where tenant_id = $1
  and (cardinality(sqlc.arg(statuses)::text[]) = 0 or status = any(sqlc.arg(statuses)::text[]))
  and (sqlc.narg(categories)::uuid[] is null or category_id = any(sqlc.narg(categories)::uuid[]))
  and (sqlc.narg(student_id)::uuid is null or student_id = sqlc.narg(student_id))
order by target_at, raised_at
limit $2;

-- name: LockStudentRequests :exec
-- A student's requests are raised one at a time, so the cap on live ones holds.
select pg_advisory_xact_lock(hashtextextended('helpdesk_requests:' || sqlc.arg(student_id)::uuid::text, 0));

-- name: ListQueue :many
-- The requests an office member reaches, scoped here so other offices' requests never fill the
-- limit: whole categories, or a category at a faculty or a department ("category/unit" pairs).
select * from helpdesk_requests
where tenant_id = $1
  and (cardinality(sqlc.arg(statuses)::text[]) = 0 or status = any(sqlc.arg(statuses)::text[]))
  and (not sqlc.arg(scoped)::boolean
    or category_id = any(sqlc.arg(whole)::uuid[])
    or (category_id::text || '/' || faculty_id::text) = any(sqlc.arg(at_faculty)::text[])
    or (category_id::text || '/' || department_id::text) = any(sqlc.arg(at_department)::text[]))
  and (sqlc.narg(owner_id)::uuid is null or owner_id = sqlc.narg(owner_id))
  and (sqlc.narg(late_at)::timestamptz is null or target_at < sqlc.narg(late_at))
order by case when sqlc.arg(newest)::boolean then coalesce(closed_at, resolved_at, raised_at) end desc, target_at, raised_at
limit $2;

-- name: UpdateRequest :execrows
update helpdesk_requests set category_id = $3, status = $4, owner_id = $5, target_at = $6, paused_at = $7, first_reply_at = $8,
  resolved_at = $9, closed_at = $10, version = version + 1
where tenant_id = $1 and id = $2 and version = $11;

-- ---------- thread ----------

-- name: InsertMessage :exec
insert into helpdesk_messages (id, tenant_id, request_id, kind, author_id, from_staff, body, event, at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Messages :many
select * from helpdesk_messages where tenant_id = $1 and request_id = $2 order by at, id;

-- name: NextRequestNumber :one
insert into helpdesk_counters (tenant_id, year, next_value) values ($1, $2, 2)
on conflict (tenant_id, year) do update set next_value = helpdesk_counters.next_value + 1
returning next_value - 1;
