-- name: InsertVersion :exec
insert into academic_rule_versions (id, tenant_id, faculty_id, from_year, status, rules, origin, copied_from,
                                    version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10);

-- name: GetVersion :one
select * from academic_rule_versions where tenant_id = $1 and id = $2;

-- name: GetVersionForUpdate :one
select * from academic_rule_versions where tenant_id = $1 and id = $2 for update;

-- name: ListVersions :many
-- Newest first (ids are time-ordered), keyset on id. scope: '' (all), 'university' or 'faculty'.
select * from academic_rule_versions
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.arg(scope)::text = ''
       or (sqlc.arg(scope)::text = 'university' and faculty_id is null)
       or (sqlc.arg(scope)::text = 'faculty' and faculty_id is not null))
  and (sqlc.narg(faculty_id)::uuid is null or faculty_id = sqlc.narg(faculty_id))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(after)::uuid is null or id < sqlc.narg(after))
order by id desc
limit sqlc.arg(row_limit);

-- name: ListApproved :many
-- Every approved version, oldest year first (phases, what changed, what is in force).
select * from academic_rule_versions
where tenant_id = $1 and status = 'approved'
order by from_year, number, minor;

-- name: UpdateVersion :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update academic_rule_versions set
  number = $3, minor = $4, from_year = $5, status = $6, rules = $7, reason = $8, proposed_by = $9, proposed_at = $10,
  decided_by = $11, decided_at = $12, comment = $13, version = $14, updated_at = $15
where tenant_id = $1 and id = $2 and version = $14 - 1;

-- name: DeleteVersion :execrows
delete from academic_rule_versions where tenant_id = $1 and id = $2 and version = $3 and status = 'draft';

-- name: NextNumber :one
-- The next university version number.
select (coalesce(max(number), 0) + 1)::int from academic_rule_versions where tenant_id = $1 and faculty_id is null;

-- name: NextMinor :one
-- The next override number on top of university version $2.
select (coalesce(max(minor), 0) + 1)::int from academic_rule_versions where tenant_id = $1 and number = $2;
