-- name: GetYearOn :one
-- The year containing a date. Drafts don't count: nobody else uses a calendar until it is published.
select id, code, starts_on, ends_on
from academic_years
where tenant_id = sqlc.arg(tenant_id) and status <> 'draft'
  and sqlc.arg(on_date)::date between starts_on and ends_on
order by starts_on desc
limit 1;

-- ---------- years ----------

-- name: InsertYear :exec
insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetYear :one
select id, code, starts_on, ends_on, status, version, published_at, closed_at, created_at
from academic_years where tenant_id = $1 and id = $2;

-- name: LockYear :exec
select 1 from academic_years where tenant_id = $1 and id = $2 for update;

-- name: ListYears :many
-- Newest first. Drafts only when include_drafts.
select id, code, starts_on, ends_on, status, version, published_at, closed_at, created_at
from academic_years
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.arg(include_drafts)::boolean or status <> 'draft')
order by starts_on desc;

-- name: UpdateYear :execrows
update academic_years set code = $3, starts_on = $4, ends_on = $5, status = $6, published_at = $7, closed_at = $8, version = $9
where tenant_id = $1 and id = $2 and version = $9 - 1;

-- name: DeleteYear :exec
delete from academic_years where tenant_id = $1 and id = $2 and status = 'draft';

-- name: HasPublishedYear :one
select exists (select 1 from academic_years where tenant_id = $1 and status = 'published');

-- ---------- semesters ----------

-- name: InsertSemester :exec
insert into semesters (id, tenant_id, year_id, number, name_en, name_fr, starts_on, ends_on)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListSemesters :many
select id, year_id, number, name_en, name_fr, starts_on, ends_on from semesters
where tenant_id = $1 and year_id = $2 order by number;

-- name: SemesterYearID :one
-- The academic year a semester belongs to.
select year_id from semesters where tenant_id = $1 and id = $2;

-- name: UpdateSemester :exec
update semesters set number = $3, name_en = $4, name_fr = $5, starts_on = $6, ends_on = $7, version = version + 1
where tenant_id = $1 and id = $2;

-- name: DeleteSemester :exec
delete from semesters where tenant_id = $1 and id = $2;

-- ---------- windows ----------

-- name: InsertWindow :exec
insert into calendar_windows (id, tenant_id, semester_id, type, faculty_id, starts_on, ends_on, original_ends_on)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListWindows :many
select w.id, w.semester_id, w.type, w.faculty_id, w.starts_on, w.ends_on, w.original_ends_on
from calendar_windows w join semesters s on s.tenant_id = w.tenant_id and s.id = w.semester_id
where w.tenant_id = $1 and s.year_id = $2
order by w.starts_on, w.type, w.faculty_id nulls first;

-- name: UpdateWindow :exec
update calendar_windows set starts_on = $3, ends_on = $4, original_ends_on = $5, version = version + 1
where tenant_id = $1 and id = $2;

-- name: DeleteWindow :exec
delete from calendar_windows where tenant_id = $1 and id = $2;

-- name: OpenWindows :many
-- The windows open on a day, in published years, as one faculty sees them: a Dean's override
-- for that faculty replaces the institution's window of the same type in the same semester.
-- faculty_id null: the institution's windows only.
select w.id, w.semester_id, w.type, w.faculty_id, w.starts_on, w.ends_on, w.original_ends_on
from calendar_windows w
join semesters s on s.tenant_id = w.tenant_id and s.id = w.semester_id
join academic_years y on y.tenant_id = s.tenant_id and y.id = s.year_id
where w.tenant_id = sqlc.arg(tenant_id) and y.status = 'published'
  and (sqlc.narg(type)::text is null or w.type = sqlc.narg(type))
  and sqlc.arg(on_date)::date between w.starts_on and w.ends_on
  and (w.faculty_id = sqlc.narg(faculty_id)
       or (w.faculty_id is null and not exists (
             select 1 from calendar_windows o
             where o.tenant_id = w.tenant_id and o.semester_id = w.semester_id and o.type = w.type
               and o.faculty_id = sqlc.narg(faculty_id))))
order by w.type;

-- ---------- closures ----------

-- name: InsertClosure :exec
insert into calendar_closures (id, tenant_id, year_id, kind, name_en, name_fr, starts_on, ends_on)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListClosures :many
select id, year_id, kind, name_en, name_fr, starts_on, ends_on from calendar_closures
where tenant_id = $1 and year_id = $2 order by starts_on;

-- name: DeleteClosure :exec
delete from calendar_closures where tenant_id = $1 and id = $2;
