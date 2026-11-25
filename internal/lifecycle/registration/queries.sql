-- sqlc queries for lifecycle/registration → ./db (make gen-sql).

-- ---------- offerings (A-15) ----------

-- name: InsertOffering :exec
insert into offerings (id, tenant_id, semester_id, course_id, department_id, group_code, course_code, title_en, title_fr,
                       credits, capacity, seats_taken, status, return_comment, submitted_by, submitted_at, decided_by,
                       decided_at, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21);

-- name: UpdateOffering :execrows
update offerings set group_code = $3, capacity = $4, status = $5, return_comment = $6, submitted_by = $7,
  submitted_at = $8, decided_by = $9, decided_at = $10, version = version + 1, updated_at = $11
where tenant_id = $1 and id = $2 and version = $12;

-- name: DeleteOffering :exec
delete from offerings where tenant_id = $1 and id = $2;

-- name: GetOffering :one
select * from offerings where tenant_id = $1 and id = $2;

-- name: GetOfferingForUpdate :one
select * from offerings where tenant_id = $1 and id = $2 for update;

-- name: ListOfferings :many
select o.* from offerings o
where o.tenant_id = sqlc.arg(tenant_id) and o.semester_id = sqlc.arg(semester_id)
  and (sqlc.narg(departments)::uuid[] is null or o.department_id = any(sqlc.narg(departments)::uuid[]))
  and (sqlc.narg(course_id)::uuid is null or o.course_id = sqlc.narg(course_id))
  and (sqlc.narg(status)::text is null or o.status = sqlc.narg(status))
  and (sqlc.narg(lecturer)::uuid is null or exists (
        select 1 from offering_lecturers l where l.tenant_id = o.tenant_id and l.offering_id = o.id
          and l.person_id = sqlc.narg(lecturer)))
order by o.course_code, o.group_code
limit sqlc.arg(max_rows);

-- name: ApprovedOfferingsFor :many
select * from offerings
where tenant_id = $1 and semester_id = $2 and course_id = any(sqlc.arg(courses)::uuid[]) and status = 'approved'
order by course_code, group_code;

-- name: OfferingsByIDs :many
select * from offerings where tenant_id = $1 and id = any(sqlc.arg(ids)::uuid[]);

-- name: OfferedCourses :many
-- Courses with an offering in the semester that isn't withdrawn (the start-from-curriculum list).
select distinct course_id from offerings where tenant_id = $1 and semester_id = $2 and status <> 'withdrawn';

-- name: TakeSeat :execrows
-- The last step of a submit or add: one seat, if there's one left (no limit when capacity is null).
update offerings set seats_taken = seats_taken + 1
where tenant_id = $1 and id = $2 and status = 'approved' and (capacity is null or seats_taken < capacity);

-- name: ReleaseSeat :exec
update offerings set seats_taken = seats_taken - 1 where tenant_id = $1 and id = $2 and seats_taken > 0;

-- name: OfferingLecturers :many
select offering_id, person_id from offering_lecturers where tenant_id = $1 and offering_id = any(sqlc.arg(offerings)::uuid[]);

-- name: DeleteOfferingLecturers :exec
delete from offering_lecturers where tenant_id = $1 and offering_id = $2;

-- name: InsertOfferingLecturer :exec
insert into offering_lecturers (tenant_id, offering_id, person_id) values ($1, $2, $3);

-- name: OfferingSlots :many
select offering_id, day, starts_at, ends_at from offering_slots
where tenant_id = $1 and offering_id = any(sqlc.arg(offerings)::uuid[])
order by day, starts_at;

-- name: DeleteOfferingSlots :exec
delete from offering_slots where tenant_id = $1 and offering_id = $2;

-- name: InsertOfferingSlot :exec
insert into offering_slots (tenant_id, offering_id, day, starts_at, ends_at) values ($1, $2, $3, $4, $5);

-- ---------- registrations (S-10, S-11) ----------

-- name: InsertRegistration :execrows
-- Two first visits at once (app and web) open one draft.
insert into registrations (id, tenant_id, student_id, semester_id, programme_id, department_id, faculty_id, level, status,
                           credit_min, credit_max, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 1, $12, $12)
on conflict (tenant_id, student_id, semester_id) do nothing;

-- name: GetRegistration :one
select * from registrations where tenant_id = $1 and id = $2;

-- name: GetRegistrationForUpdate :one
select * from registrations where tenant_id = $1 and id = $2 for update;

-- name: RegistrationFor :one
select * from registrations where tenant_id = $1 and student_id = $2 and semester_id = $3;

-- name: RegistrationForUpdate :one
select * from registrations where tenant_id = $1 and student_id = $2 and semester_id = $3 for update;

-- name: UpdateRegistration :execrows
update registrations set status = $3, credit_min = $4, credit_max = $5, reference = $6, registered_at = $7,
  version = version + 1, updated_at = $8
where tenant_id = $1 and id = $2 and version = $9;

-- name: RegistrationLines :many
select * from registration_lines where tenant_id = $1 and registration_id = $2 order by added_at, offering_id;

-- name: DeleteRegistrationLines :exec
delete from registration_lines where tenant_id = $1 and registration_id = $2;

-- name: InsertRegistrationLine :exec
insert into registration_lines (tenant_id, registration_id, offering_id, course_id, credits, kind, locked, added_at)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: NextRegistrationNumber :one
insert into registration_counters (tenant_id, semester_id, next_value) values ($1, $2, 2)
on conflict (tenant_id, semester_id) do update set next_value = registration_counters.next_value + 1
returning next_value - 1;

-- name: InsertRegistrationChange :exec
insert into registration_changes (id, tenant_id, registration_id, added, dropped, credits_after, changed_by, changed_at)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListRegistrationChanges :many
select * from registration_changes where tenant_id = $1 and registration_id = $2 order by changed_at;

-- name: ClaimRegistrationKey :one
-- inserted is false when the key was already there (xmax is set by the conflict update).
insert into idempotency_keys (tenant_id, key, user_id, request_hash, response_body)
values ($1, $2, $3, $4, $5)
on conflict (tenant_id, key) do update set key = excluded.key
returning user_id, request_hash, response_body, (xmax = 0)::bool as inserted;

-- name: BoardCounts :many
-- Registrations per programme, level and status (the A-17 progress board).
select programme_id, level, status, count(*)::int as n from registrations
where tenant_id = $1 and semester_id = $2 and programme_id = any(sqlc.arg(programmes)::uuid[])
group by programme_id, level, status;

-- name: StatusesFor :many
select student_id, status from registrations
where tenant_id = $1 and semester_id = $2 and student_id = any(sqlc.arg(students)::uuid[]);

-- name: ProgrammeStatuses :many
-- Who has a registration for the semester in a programme (the not-registered list, paged).
select student_id, status from registrations
where tenant_id = $1 and semester_id = $2 and programme_id = $3;

-- name: ClassList :many
-- Registered students on an offering (drafts don't count).
select r.student_id from registration_lines l
join registrations r on r.tenant_id = l.tenant_id and r.id = l.registration_id
where l.tenant_id = $1 and l.offering_id = $2 and r.status = 'registered';

-- name: Cohorts :many
-- Registered students per programme and level (the cohorts a jury deliberates on, A-20).
select programme_id, faculty_id, level, count(*)::int as n from registrations
where tenant_id = $1 and semester_id = $2 and status = 'registered'
group by programme_id, faculty_id, level;

-- name: CohortLines :many
-- Every course line of a cohort's registered students (A-20).
select r.student_id, l.offering_id, l.course_id, l.credits from registrations r
join registration_lines l on l.tenant_id = r.tenant_id and l.registration_id = r.id
where r.tenant_id = $1 and r.semester_id = $2 and r.programme_id = $3 and r.level = $4 and r.status = 'registered'
order by r.student_id, l.offering_id;

-- ---------- exceptions (A-17) ----------

-- name: InsertException :exec
insert into registration_exceptions (id, tenant_id, student_id, semester_id, department_id, kind, status, reason, credits,
                                     until_on, requested_by, requested_at, decided_by, decided_at, decision_note, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: UpdateException :execrows
update registration_exceptions set status = $3, until_on = $4, decided_by = $5, decided_at = $6, decision_note = $7,
  version = version + 1
where tenant_id = $1 and id = $2 and version = $8;

-- name: GetException :one
select * from registration_exceptions where tenant_id = $1 and id = $2;

-- name: GetExceptionForUpdate :one
select * from registration_exceptions where tenant_id = $1 and id = $2 for update;

-- name: ListExceptions :many
select * from registration_exceptions
where tenant_id = sqlc.arg(tenant_id) and semester_id = sqlc.arg(semester_id)
  and (sqlc.narg(kind)::text is null or kind = sqlc.narg(kind))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(departments)::uuid[] is null or department_id = any(sqlc.narg(departments)::uuid[]))
  and (sqlc.narg(student_id)::uuid is null or student_id = sqlc.narg(student_id))
order by requested_at
limit sqlc.arg(max_rows);

-- name: LateUntil :one
select until_on from registration_exceptions
where tenant_id = $1 and student_id = $2 and semester_id = $3 and kind = 'late' and status = 'approved'
order by until_on desc limit 1;

-- name: CreditMax :one
select credits from registration_exceptions
where tenant_id = $1 and student_id = $2 and semester_id = $3 and kind = 'over_credit' and status = 'approved'
order by credits desc limit 1;
