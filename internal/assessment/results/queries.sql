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

-- ---------- grade appeals (A-21) ----------

-- name: PublishedResult :one
-- A student's published line of a deliberation, locked: a grade change rewrites it.
select r.*, d.semester_id, d.faculty_id, d.published_at
from deliberation_results r join deliberations d on d.tenant_id = r.tenant_id and d.id = r.deliberation_id
where r.tenant_id = $1 and r.student_id = $2 and d.status = 'published'
  and r.courses @> jsonb_build_array(jsonb_build_object('offeringId', sqlc.arg(offering_id)::text))
for update of r;

-- name: UpdateResult :exec
update deliberation_results set attempted = $4, earned = $5, gpa = $6, proposal = $7, outcome = $8, courses = $9
where tenant_id = $1 and deliberation_id = $2 and student_id = $3;

-- name: NextAppealNumber :one
insert into appeal_counters (tenant_id, year, next_value) values ($1, $2, 2)
on conflict (tenant_id, year) do update set next_value = appeal_counters.next_value + 1
returning next_value - 1;

-- name: InsertAppeal :exec
insert into grade_appeals (id, tenant_id, reference, student_id, deliberation_id, semester_id, faculty_id, offering_id, sheet_id,
  course_code, published_total, published_grade, reason, status, filed_by, filed_at, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $16, $16);

-- name: GetAppeal :one
select * from grade_appeals where tenant_id = $1 and id = $2;

-- name: GetAppealForUpdate :one
select * from grade_appeals where tenant_id = $1 and id = $2 for update;

-- name: ListAppeals :many
select * from grade_appeals
where tenant_id = $1
  and (sqlc.narg(semester_id)::uuid is null or semester_id = sqlc.narg(semester_id))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(marker_id)::uuid is null or marker_id = sqlc.narg(marker_id))
  and (sqlc.narg(open)::boolean is null or (status in ('filed', 'at_dean', 'second_marking')) = sqlc.narg(open))
order by filed_at desc
limit $2;

-- name: UpdateAppeal :execrows
update grade_appeals set status = $3, sent_by = $4, sent_at = $5, marker_id = $6, mark_by = $7, blind = $8, marker_note = $9,
  assigned_by = $10, assigned_at = $11, second_exam = $12, second_total = $13, marked_at = $14, decided_by = $15,
  decided_at = $16, new_total = $17, new_grade = $18, decision = $19, version = version + 1, updated_at = $20
where tenant_id = $1 and id = $2 and version = $21;

-- name: InsertGradeChange :exec
insert into grade_changes (id, tenant_id, student_id, deliberation_id, semester_id, faculty_id, offering_id, course_code, kind,
  appeal_id, from_total, from_grade, to_total, to_grade, from_gpa, to_gpa, from_outcome, to_outcome, reason, decided_by, decided_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21);

-- name: GradeChangesInSemester :many
select * from grade_changes where tenant_id = $1 and semester_id = $2 order by decided_at desc limit $3;

-- ---------- resit sheets (A-21) ----------

-- name: InsertResitSheet :exec
insert into resit_sheets (id, tenant_id, semester_id, offering_id, department_id, faculty_id, course_code, mode, mark_max, cap,
  cap_total, status, opened_by, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15);

-- name: InsertResitMark :exec
insert into resit_marks (tenant_id, sheet_id, student_id, first_total, first_grade, ca) values ($1, $2, $3, $4, $5, $6);

-- name: GetResitSheet :one
select * from resit_sheets where tenant_id = $1 and id = $2;

-- name: GetResitSheetForUpdate :one
select * from resit_sheets where tenant_id = $1 and id = $2 for update;

-- name: ResitSheetsInSemester :many
select * from resit_sheets where tenant_id = $1 and semester_id = $2 order by course_code;

-- name: ResitSheetsInStatus :many
select * from resit_sheets where tenant_id = $1 and status = $2 order by updated_at limit $3;

-- name: ResitMarks :many
select * from resit_marks where tenant_id = $1 and sheet_id = $2 order by student_id;

-- name: SetResitMark :exec
update resit_marks set tenths = $4, flag = $5, entered_by = $6, entered_at = $7
where tenant_id = $1 and sheet_id = $2 and student_id = $3;

-- name: UpdateResitSheet :execrows
update resit_sheets set status = $3, return_comment = $4, submitted_by = $5, submitted_at = $6, approved_by = $7, approved_at = $8,
  version = version + 1, updated_at = $9
where tenant_id = $1 and id = $2 and version = $10;

-- name: AddResitEntrant :exec
insert into resit_entrants (tenant_id, sheet_id, user_id) values ($1, $2, $3) on conflict do nothing;

-- name: ResitEntrants :many
select user_id from resit_entrants where tenant_id = $1 and sheet_id = $2 order by user_id;
