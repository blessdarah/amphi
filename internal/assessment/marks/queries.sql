-- name: InsertSheet :exec
insert into marks_sheets (id, tenant_id, offering_id, semester_id, course_id, department_id, faculty_id, course_code, group_code,
                          ca_weight, exam_weight, status, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14);

-- name: GetSheet :one
select * from marks_sheets where tenant_id = $1 and id = $2;

-- name: GetSheetForUpdate :one
select * from marks_sheets where tenant_id = $1 and id = $2 for update;

-- name: GetSheetByOffering :one
select * from marks_sheets where tenant_id = $1 and offering_id = $2;

-- name: ListSheets :many
-- A semester's sheets, optionally in one status.
select * from marks_sheets
where tenant_id = sqlc.arg(tenant_id) and semester_id = sqlc.arg(semester_id)
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
order by course_code, group_code;

-- name: ListSheetsInStatus :many
-- Every sheet in a status, any semester (the Inbox).
select * from marks_sheets where tenant_id = $1 and status = $2 order by submitted_at, id limit $3;

-- name: UpdateSheet :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update marks_sheets set
  status = $3, return_comment = $4, submitted_by = $5, submitted_at = $6, approved_at = $7, version = $8, updated_at = $9
where tenant_id = $1 and id = $2 and version = $8 - 1;

-- name: ListItems :many
select * from marks_items where tenant_id = $1 and sheet_id = $2 order by position;

-- name: DeleteItems :exec
delete from marks_items where tenant_id = $1 and sheet_id = $2;

-- name: InsertItem :exec
insert into marks_items (tenant_id, sheet_id, code, name, max_tenths, position) values ($1, $2, $3, $4, $5, $6);

-- name: DeleteCellsNotIn :exec
-- Marks of removed CA items go with them; the exam ('') always stays.
delete from marks_cells where tenant_id = $1 and sheet_id = $2 and item <> '' and not (item = any(sqlc.arg(items)::text[]));

-- name: ListCells :many
select * from marks_cells where tenant_id = $1 and sheet_id = $2;

-- name: UpsertCell :exec
insert into marks_cells (tenant_id, sheet_id, student_id, item, tenths, flag, entered_by, entered_at)
values ($1, $2, $3, $4, $5, $6, $7, $8)
on conflict (tenant_id, sheet_id, student_id, item) do update
  set tenths = excluded.tenths, flag = excluded.flag, entered_by = excluded.entered_by, entered_at = excluded.entered_at;

-- name: DeleteCell :exec
delete from marks_cells where tenant_id = $1 and sheet_id = $2 and student_id = $3 and item = $4;

-- name: ListEntrants :many
select user_id from marks_entrants where tenant_id = $1 and sheet_id = $2;

-- name: AddEntrant :exec
insert into marks_entrants (tenant_id, sheet_id, user_id) values ($1, $2, $3) on conflict do nothing;

-- name: ListDecisions :many
select * from marks_decisions where tenant_id = $1 and sheet_id = $2 order by decided_at, id;

-- name: InsertDecision :exec
insert into marks_decisions (id, tenant_id, sheet_id, stage, outcome, decided_by, decided_at, comment)
values ($1, $2, $3, $4, $5, $6, $7, $8);
