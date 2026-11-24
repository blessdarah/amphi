-- name: InsertVersion :exec
insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status,
                                 copied_from, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11);

-- name: GetVersion :one
select * from curriculum_versions where tenant_id = $1 and id = $2;

-- name: GetVersionForUpdate :one
select * from curriculum_versions where tenant_id = $1 and id = $2 for update;

-- name: ListVersions :many
-- Newest first (ids are time-ordered), keyset on id.
select * from curriculum_versions
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(programme_id)::uuid is null or programme_id = sqlc.narg(programme_id))
  and (sqlc.narg(department_id)::uuid is null or department_id = sqlc.narg(department_id))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(after)::uuid is null or id < sqlc.narg(after))
order by id desc
limit sqlc.arg(row_limit);

-- name: UpdateVersion :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update curriculum_versions set
  from_year = $3, notes = $4, status = $5, submitted_by = $6, submitted_at = $7, approved_at = $8,
  version = $9, updated_at = $10
where tenant_id = $1 and id = $2 and version = $9 - 1;

-- name: DeleteVersion :execrows
delete from curriculum_versions
where tenant_id = $1 and id = $2 and version = $3 and status in ('draft', 'returned');

-- name: NextNumber :one
select (coalesce(max(number), 0) + 1)::int from curriculum_versions where tenant_id = $1 and programme_id = $2;

-- name: ListGroups :many
select * from curriculum_groups where tenant_id = $1 and version_id = $2 order by level, semester, code;

-- name: ListEntries :many
select * from curriculum_entries where tenant_id = $1 and version_id = $2
order by level, semester, option_code, kind, course_code;

-- name: ListDecisions :many
select * from curriculum_decisions where tenant_id = $1 and version_id = $2 order by decided_at, id;

-- name: DeleteGroups :exec
delete from curriculum_groups where tenant_id = $1 and version_id = $2;

-- name: DeleteEntries :exec
delete from curriculum_entries where tenant_id = $1 and version_id = $2;

-- name: InsertGroup :exec
insert into curriculum_groups (tenant_id, version_id, code, level, semester, option_code, name_en, name_fr, min_credits)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertEntry :exec
insert into curriculum_entries (tenant_id, version_id, course_id, option_code, level, semester, kind, group_code,
                                course_code, credits)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: InsertDecision :exec
insert into curriculum_decisions (id, tenant_id, version_id, stage, outcome, decided_by, decided_at, comment, reference)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ApprovedYears :many
select programme_id, from_year from curriculum_versions
where tenant_id = $1 and status = 'approved' and programme_id = any(sqlc.arg(programme_ids)::uuid[]);

-- name: LatestApproved :one
select * from curriculum_versions
where tenant_id = $1 and programme_id = $2 and status = 'approved' and from_year < $3
order by from_year desc
limit 1;

-- name: CourseInApproved :one
-- BR-FND-015: a course in any approved version can't be deleted, and its credits stay as they are.
select exists (
  select 1 from curriculum_entries e
  join curriculum_versions v on v.tenant_id = e.tenant_id and v.id = e.version_id
  where e.tenant_id = $1 and e.course_id = $2 and v.status = 'approved'
)::boolean;

-- name: CoursesInSemester :many
-- The courses an approved version puts in a semester (1 or 2): what a department offers (M07, A-15).
select distinct e.course_id from curriculum_entries e
join curriculum_versions v on v.tenant_id = e.tenant_id and v.id = e.version_id
where e.tenant_id = $1 and e.semester = $2 and v.status = 'approved';
