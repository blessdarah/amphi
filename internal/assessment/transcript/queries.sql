-- name: InsertRequest :exec
insert into document_requests (id, tenant_id, student_id, kind, copies, language, reference, status, note,
  requested_by, requested_at, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: GetRequest :one
select * from document_requests where tenant_id = $1 and id = $2;

-- name: GetRequestForUpdate :one
select * from document_requests where tenant_id = $1 and id = $2 for update;

-- name: ListRequests :many
select * from document_requests
where tenant_id = $1
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(student_id)::uuid is null or student_id = sqlc.narg(student_id))
order by requested_at desc
limit $2;

-- name: UpdateRequest :execrows
update document_requests set status = $3, decided_by = $4, decided_at = $5, cancel_reason = $6, document_id = $7,
  reissue_due = $9, version = version + 1
where tenant_id = $1 and id = $2 and version = $8;

-- name: NextDocumentNumber :one
insert into document_counters (tenant_id, prefix, year, next_value) values ($1, $2, $3, 2)
on conflict (tenant_id, prefix, year) do update set next_value = document_counters.next_value + 1
returning next_value - 1;

-- name: InsertDocument :exec
insert into official_documents (id, tenant_id, kind, student_id, request_id, code, status, content, issued_by, issued_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetDocument :one
select * from official_documents where tenant_id = $1 and id = $2;

-- name: GetDocumentForUpdate :one
select * from official_documents where tenant_id = $1 and id = $2 for update;

-- name: DocumentByCode :one
select * from official_documents where tenant_id = $1 and code = $2;

-- name: UpdateDocument :exec
update official_documents set status = $3, revoked_at = $4, revoked_by = $5, revoke_reason = $6, replaced_by = $7,
  superseded_at = $8
where tenant_id = $1 and id = $2;

-- name: DocumentsForRequest :many
select * from official_documents where tenant_id = $1 and request_id = $2 order by issued_at desc;

-- name: ValidTranscriptsFor :many
-- A student's transcripts still valid, locked: a grade change supersedes them (A-21).
select * from official_documents where tenant_id = $1 and student_id = $2 and kind = 'transcript' and status = 'valid'
for update;

-- name: ReissuesDue :many
select * from document_requests where tenant_id = $1 and reissue_due order by requested_at limit $2;
