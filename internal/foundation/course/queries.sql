-- name: InsertCourse :exec
insert into courses (id, tenant_id, department_id, code, title_en, title_fr, credits,
                     lecture_hours, tutorial_hours, practical_hours, ca_weight, exam_weight,
                     language, description, learning_outcomes, status, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18);

-- name: GetCourse :one
select * from courses
where tenant_id = $1 and id = $2 and status <> 'deleted';

-- name: GetCourseForUpdate :one
select * from courses
where tenant_id = $1 and id = $2 and status <> 'deleted'
for update;

-- name: ListCourses :many
-- Keyset pagination on code. q matches a code prefix or part of either title.
select * from courses
where tenant_id = sqlc.arg(tenant_id)
  and status <> 'deleted'
  and (sqlc.narg(department_id)::uuid is null or department_id = sqlc.narg(department_id))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(credits)::int is null or credits = sqlc.narg(credits))
  and (sqlc.narg(q)::text is null
       or code ilike sqlc.narg(q) || '%'
       or title_en ilike '%' || sqlc.narg(q) || '%'
       or title_fr ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after)::text is null or code > sqlc.narg(after))
order by code
limit sqlc.arg(row_limit);

-- name: UpdateCourse :execrows
-- Optimistic concurrency: only applies when the row is still at the version that was read.
update courses set
  title_en = $3, title_fr = $4, credits = $5,
  lecture_hours = $6, tutorial_hours = $7, practical_hours = $8,
  ca_weight = $9, exam_weight = $10, language = $11, description = $12, learning_outcomes = $13,
  status = $14, retired_at = $15, version = $16, updated_at = $17
where tenant_id = $1 and id = $2 and version = $16 - 1;

-- name: CountActiveInDepartment :one
select count(*)::int from courses where tenant_id = $1 and department_id = $2 and status = 'active';

-- name: ListTakenCodes :many
-- Codes already used by any course, deleted ones included: codes are never reused.
select code from courses where tenant_id = sqlc.arg(tenant_id) and code = any(sqlc.arg(codes)::text[]);

-- name: CountActiveByDepartment :many
-- Active courses per department, for the structure pages (US-M01-10).
select department_id, count(*)::int as courses from courses
where tenant_id = $1 and status = 'active'
group by department_id;

-- name: CoursesByIDs :many
-- Courses with these ids that still exist (deleted courses are left out), e.g. for a curriculum.
select * from courses where tenant_id = $1 and id = any(sqlc.arg(ids)::uuid[]) and status <> 'deleted';
