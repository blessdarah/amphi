-- name: InsertDeliberation :exec
insert into deliberations (id, tenant_id, semester_id, programme_id, level, faculty_id, status, ends_on,
  convened_by, convened_at, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12);

-- name: GetDeliberation :one
select * from deliberations where tenant_id = $1 and id = $2;

-- name: GetDeliberationForUpdate :one
select * from deliberations where tenant_id = $1 and id = $2 for update;

-- name: DeliberationsForSemester :many
select * from deliberations where tenant_id = $1 and semester_id = $2 order by level, programme_id;

-- name: DeliberationsInStatus :many
select * from deliberations where tenant_id = $1 and status = $2 order by updated_at limit $3;

-- name: UpdateDeliberation :execrows
update deliberations set status = $3, minutes = $4, signed_by = $5, signed_at = $6, published_by = $7, published_at = $8,
  version = version + 1, updated_at = $9
where tenant_id = $1 and id = $2 and version = $10;

-- name: InsertMember :exec
insert into deliberation_members (tenant_id, deliberation_id, user_id, president) values ($1, $2, $3, $4);

-- name: ListMembers :many
select * from deliberation_members where tenant_id = $1 and deliberation_id = $2 order by president desc, user_id;

-- name: MembersOf :many
select * from deliberation_members where tenant_id = $1 and deliberation_id = any(sqlc.arg(deliberations)::uuid[]);

-- name: DeleteDecisions :exec
delete from deliberation_decisions where tenant_id = $1 and deliberation_id = $2;

-- name: InsertDecision :exec
insert into deliberation_decisions (tenant_id, deliberation_id, student_id, outcome, reason, decided_by, decided_at)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: ListDecisions :many
select * from deliberation_decisions where tenant_id = $1 and deliberation_id = $2 order by decided_at;

-- name: InsertResult :exec
insert into deliberation_results (tenant_id, deliberation_id, student_id, attempted, earned, gpa, proposal, outcome,
  reason, decided_by, courses)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: ListResults :many
select * from deliberation_results where tenant_id = $1 and deliberation_id = $2;

-- name: PublishedForStudent :many
-- A student's published results, oldest first (transcripts, M16).
select d.semester_id, d.programme_id, d.level, d.faculty_id, d.published_at, r.attempted, r.earned, r.gpa, r.outcome, r.courses
from deliberation_results r
join deliberations d on d.tenant_id = r.tenant_id and d.id = r.deliberation_id
where r.tenant_id = $1 and r.student_id = $2 and d.status = 'published'
order by d.published_at;

-- name: PublishedInSemester :many
-- The published deliberations of a semester, with their results (the resit list, A-21).
select d.id as deliberation_id, d.programme_id, d.level, d.faculty_id, r.student_id, r.outcome, r.courses
from deliberations d
join deliberation_results r on r.tenant_id = d.tenant_id and r.deliberation_id = d.id
where d.tenant_id = $1 and d.semester_id = $2 and d.status = 'published';
