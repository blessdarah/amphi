-- name: InsertFile :exec
insert into files (id, tenant_id, owner_id, purpose, object_key, file_name, content_type, size_bytes, status, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetFile :one
select * from files where tenant_id = $1 and id = $2;

-- name: GetFileForUpdate :one
select * from files where tenant_id = $1 and id = $2 for update;

-- name: UpdateFile :exec
update files set size_bytes = $3, status = $4, uploaded_at = $5 where tenant_id = $1 and id = $2;
