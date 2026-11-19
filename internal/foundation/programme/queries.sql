-- name: InsertProgramme :exec
insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
                        levels, total_credits, mode, min_semester_credits, max_semester_credits, status, version,
                        activated_at, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18);

-- name: InsertOption :exec
insert into programme_options (tenant_id, programme_id, code, name_en, name_fr, from_level)
values ($1, $2, $3, $4, $5, $6);

-- name: InsertContributor :exec
insert into programme_contributors (tenant_id, programme_id, department_id) values ($1, $2, $3);

-- name: DeleteOptions :exec
delete from programme_options where tenant_id = $1 and programme_id = $2;

-- name: DeleteContributors :exec
delete from programme_contributors where tenant_id = $1 and programme_id = $2;

-- name: GetProgramme :one
select * from programmes where tenant_id = $1 and id = $2;

-- name: GetProgrammeForUpdate :one
select * from programmes where tenant_id = $1 and id = $2 for update;

-- name: ListOptions :many
select * from programme_options where tenant_id = $1 and programme_id = $2 order by from_level, code;

-- name: ListContributors :many
select department_id from programme_contributors where tenant_id = $1 and programme_id = $2 order by department_id;

-- name: ListProgrammes :many
-- Keyset pagination on code. q matches a code prefix or part of either name.
select * from programmes
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(department_id)::uuid is null or department_id = sqlc.narg(department_id))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(cycle)::text is null or cycle = sqlc.narg(cycle))
  and (sqlc.narg(q)::text is null
       or code ilike sqlc.narg(q) || '%'
       or name_en ilike '%' || sqlc.narg(q) || '%'
       or name_fr ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after)::text is null or code > sqlc.narg(after))
order by code
limit sqlc.arg(row_limit);

-- name: UpdateProgramme :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update programmes set
  name_en = $3, name_fr = $4, cycle = $5, qualification_en = $6, qualification_fr = $7,
  levels = $8, total_credits = $9, mode = $10, min_semester_credits = $11, max_semester_credits = $12,
  status = $13, activated_at = $14, closed_at = $15, retired_at = $16, version = $17, updated_at = $18
where tenant_id = $1 and id = $2 and version = $17 - 1;

-- name: DeleteProgramme :execrows
delete from programmes where tenant_id = $1 and id = $2 and version = $3 and status = 'draft';

-- name: CountOpenInDepartment :one
-- Programmes a department still owns: anything not retired (BR-FND-002).
select count(*)::int from programmes where tenant_id = $1 and department_id = $2 and status <> 'retired';

-- name: TakenCodes :many
select code from programmes where tenant_id = $1 and code = any(sqlc.arg(codes)::text[]);

-- name: CountOpenByDepartment :many
-- Open programmes per department, for the structure pages (US-M01-10).
select department_id, count(*)::int as programmes from programmes
where tenant_id = $1 and status <> 'retired'
group by department_id;

-- name: IDsInDepartment :many
select id from programmes where tenant_id = $1 and department_id = $2;
