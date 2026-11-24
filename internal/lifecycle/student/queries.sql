-- name: GetStudent :one
select * from students where tenant_id = $1 and id = $2;

-- name: GetStudentForUpdate :one
select * from students where tenant_id = $1 and id = $2 for update;

-- name: GetStudentIDByPerson :one
select id from students where tenant_id = $1 and person_id = $2;

-- name: IsEnrolledFor :one
select exists (
  select 1 from student_year_enrolments
  where tenant_id = $1 and student_id = $2 and academic_year_id = $3
);

-- name: CountCurrentInProgramme :one
-- Students still studying in a programme: not withdrawn or graduated.
select count(*)::int from students
where tenant_id = $1 and programme_id = $2 and status in ('active', 'deferred', 'suspended');

-- name: AnyStudents :one
-- Whether any student record exists (a matricule was issued): locks the matricule format (BR-FND-007).
select exists (select 1 from students where tenant_id = $1)::boolean;

-- name: CountCurrentByFaculty :many
-- Students still studying, per faculty: for the structure pages and archiving a faculty.
select faculty_id, count(*)::int as students from students
where tenant_id = $1 and status in ('active', 'deferred', 'suspended')
group by faculty_id;

-- name: CountInProgrammes :one
-- Student records of any status on these programmes (a department can't move under them).
select count(*)::int from students where tenant_id = $1 and programme_id = any(sqlc.arg(programmes)::uuid[]);

-- name: ListCategories :many
-- The student categories in use (the fee structures matrix, A-09).
select distinct category from students where tenant_id = $1 order by category;

-- name: GetHolder :one
-- The name and matricule printed on a receipt.
select s.matricule, p.family_name, p.given_names
from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = $1 and s.id = $2;

-- name: GetHolderByMatricule :one
-- A student found by matricule, any case (a cashier assigning a statement line, A-10).
select s.id, s.matricule, p.family_name, p.given_names
from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = $1 and upper(s.matricule) = upper(sqlc.arg(matricule)::text);

-- name: EnrolledCounts :many
-- Active students enrolled for a year, per programme and level (the registration board, A-17).
select s.programme_id, s.level, count(*)::int as n
from students s join student_year_enrolments e on e.tenant_id = s.tenant_id and e.student_id = s.id
where s.tenant_id = $1 and e.academic_year_id = $2 and s.status = 'active'
group by s.programme_id, s.level;

-- name: EnrolledIn :many
-- Active students of a programme enrolled for a year, by matricule (the not-registered list).
select s.id, s.matricule, s.programme_id, s.level, p.family_name, p.given_names
from students s
join student_year_enrolments e on e.tenant_id = s.tenant_id and e.student_id = s.id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = $1 and e.academic_year_id = $2 and s.status = 'active' and s.programme_id = $3
  and (sqlc.narg(level)::int is null or s.level = sqlc.narg(level))
order by s.matricule
limit 5000;

-- name: EnrolledPage :many
-- A page of EnrolledIn without the excluded students and, when only_ids is set, just those (the
-- not-registered list: exclude who registered). q: matricule prefix or part of a name.
select s.id, s.matricule, s.programme_id, s.level, p.family_name, p.given_names
from students s
join student_year_enrolments e on e.tenant_id = s.tenant_id and e.student_id = s.id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = sqlc.arg(tenant_id) and e.academic_year_id = sqlc.arg(academic_year_id) and s.status = 'active'
  and s.programme_id = sqlc.arg(programme_id)
  and (sqlc.narg(level)::int is null or s.level = sqlc.narg(level))
  and not (s.id = any(sqlc.arg(exclude)::uuid[]))
  and (sqlc.narg(only_ids)::uuid[] is null or s.id = any(sqlc.narg(only_ids)::uuid[]))
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
order by s.matricule
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: EnrolledTally :many
-- How many students EnrolledPage has on every page, by level and whether they are in started
-- (the not-registered list's tabs and level filter).
select s.level, (s.id = any(sqlc.arg(started)::uuid[]))::boolean as started, count(*)::int as n
from students s
join student_year_enrolments e on e.tenant_id = s.tenant_id and e.student_id = s.id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = sqlc.arg(tenant_id) and e.academic_year_id = sqlc.arg(academic_year_id) and s.status = 'active'
  and s.programme_id = sqlc.arg(programme_id)
  and not (s.id = any(sqlc.arg(exclude)::uuid[]))
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
group by s.level, 2;

-- name: StudentRows :many
select s.id, s.matricule, s.programme_id, s.level, p.family_name, p.given_names, s.faculty_id
from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = $1 and s.id = any(sqlc.arg(ids)::uuid[]);

-- name: StudentProfiles :many
-- What finance reads about students: eligibility for scholarships, fee lists (M17).
select s.id, s.matricule, s.programme_id, s.faculty_id, s.level, s.category, coalesce(p.sex, '')::text as sex, s.status,
       p.family_name, p.given_names
from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = $1 and s.id = any(sqlc.arg(ids)::uuid[]);

-- name: MatchingStudents :many
-- Active students enrolled in the year who meet every condition given (scholarship eligibility, M17).
select s.id, s.matricule, s.programme_id, s.faculty_id, s.level, s.category, coalesce(p.sex, '')::text as sex, s.status,
       p.family_name, p.given_names
from students s
join student_year_enrolments e on e.tenant_id = s.tenant_id and e.student_id = s.id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = sqlc.arg(tenant_id) and e.academic_year_id = sqlc.arg(academic_year_id) and s.status = 'active'
  and (sqlc.narg(min_level)::int is null or s.level >= sqlc.narg(min_level))
  and (sqlc.narg(max_level)::int is null or s.level <= sqlc.narg(max_level))
  and (cardinality(sqlc.arg(faculties)::uuid[]) = 0 or s.faculty_id = any(sqlc.arg(faculties)::uuid[]))
  and (cardinality(sqlc.arg(programmes)::uuid[]) = 0 or s.programme_id = any(sqlc.arg(programmes)::uuid[]))
  and (cardinality(sqlc.arg(categories)::text[]) = 0 or s.category = any(sqlc.arg(categories)::text[]))
  and (sqlc.arg(sex)::text = '' or p.sex = sqlc.arg(sex)::text)
order by s.matricule
limit sqlc.arg(row_limit);

-- ---------- matriculation (A-13) ----------

-- name: NextMatriculeNumber :one
-- The next number for a year and faculty. The row lock makes concurrent batches take turns.
insert into matricule_sequences (tenant_id, year, faculty_code, next_value)
values ($1, $2, $3, 2)
on conflict (tenant_id, year, faculty_code) do update set next_value = matricule_sequences.next_value + 1
returning (next_value - 1)::bigint;

-- name: PeekMatriculeNumber :one
select coalesce((select next_value from matricule_sequences m
                 where m.tenant_id = $1 and m.year = $2 and m.faculty_code = $3), 1)::bigint;

-- name: MatriculeTaken :one
select (exists (select 1 from students s where s.tenant_id = sqlc.arg(tenant_id) and s.matricule = sqlc.arg(matricule))
    or exists (select 1 from admission_candidates c where c.tenant_id = sqlc.arg(tenant_id) and c.matricule = sqlc.arg(matricule)::text and c.status = 'ready'))::boolean;

-- name: InsertPerson :exec
insert into persons (id, tenant_id, family_name, given_names, date_of_birth, place_of_birth, sex, nationality)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: InsertStudentUser :exec
insert into users (id, tenant_id, person_id, oidc_subject, status, invited_at, invite_expires_at)
values ($1, $2, $3, $4, 'invited', $5, $6);

-- name: GrantStudentRole :exec
insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by, reason)
values ($1, $2, $3, 'student', 'self', $4, $5, 'matriculated');

-- name: UserOfPerson :one
select id, oidc_subject from users where tenant_id = $1 and person_id = $2;

-- name: InsertStudent :exec
insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id, faculty_id,
                      level, category, status, phone, email, origin, entry_year, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16);

-- name: UpdateStudent :execrows
update students set
  programme_id = $3, curriculum_version_id = $4, faculty_id = $5, level = $6, status = $7,
  phone = $8, email = $9, address = $10, emergency_name = $11, emergency_phone = $12, phone_verified = $13,
  version = $14, updated_at = $15
where tenant_id = $1 and id = $2 and version = $14 - 1;

-- name: EnrolForYear :exec
insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at)
values ($1, $2, $3, $4, $5) on conflict do nothing;

-- name: FindExistingStudent :one
-- The same person already has a record (BR-LIFE-001): by email, or by name and date of birth.
select s.id from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = sqlc.arg(tenant_id)
  and (lower(s.email) = lower(sqlc.arg(email)::text)
       or (lower(p.family_name) = lower(sqlc.arg(family_name)::text)
           and lower(p.given_names) = lower(sqlc.arg(given_names)::text)
           and p.date_of_birth = sqlc.arg(date_of_birth)::date))
order by s.created_at limit 1;

-- name: InsertHistory :exec
insert into student_programme_history (id, tenant_id, student_id, kind, programme_id, curriculum_version_id, faculty_id,
                                       level, reason, recorded_by, recorded_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: ListHistory :many
select * from student_programme_history where tenant_id = $1 and student_id = $2 order by recorded_at desc;

-- name: InsertCandidate :exec
insert into admission_candidates (id, tenant_id, reference, family_name, given_names, date_of_birth, place_of_birth, sex,
  nationality, email, phone, programme_id, curriculum_version_id, level, category, entry_year, status, created_by,
  version, created_at, updated_at, person_id)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $20, $21);

-- name: GetCandidate :one
select * from admission_candidates where tenant_id = $1 and id = $2;

-- name: GetCandidateForUpdate :one
select * from admission_candidates where tenant_id = $1 and id = $2 for update;

-- name: UpdateCandidate :execrows
update admission_candidates set
  family_name = $3, given_names = $4, date_of_birth = $5, place_of_birth = $6, sex = $7, nationality = $8, email = $9,
  phone = $10, programme_id = $11, curriculum_version_id = $12, level = $13, category = $14, entry_year = $15,
  status = $16, matricule = $17, student_id = $18, last_error = $19, version = $20, updated_at = $21
where tenant_id = $1 and id = $2 and version = $20 - 1;

-- name: ListCandidates :many
select * from admission_candidates
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(programme_id)::uuid is null or programme_id = sqlc.narg(programme_id))
  and (sqlc.narg(q)::text is null or reference ilike sqlc.narg(q) || '%'
       or family_name ilike '%' || sqlc.narg(q) || '%' or given_names ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after)::text is null or reference > sqlc.narg(after))
order by reference
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: CountCandidates :many
-- The ready list's counts per status and programme, under the same search as ListCandidates.
select status, programme_id, count(*)::int as n from admission_candidates
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(q)::text is null or reference ilike sqlc.narg(q) || '%'
       or family_name ilike '%' || sqlc.narg(q) || '%' or given_names ilike '%' || sqlc.narg(q) || '%')
group by status, programme_id;

-- name: CandidateReferencesTaken :many
select reference from admission_candidates where tenant_id = sqlc.arg(tenant_id) and reference = any(sqlc.arg(refs)::text[]);

-- ---------- records (A-14, S-02) ----------

-- name: GetPerson :one
select * from persons where tenant_id = $1 and id = $2;

-- name: UpdatePerson :exec
update persons set family_name = $3, given_names = $4, date_of_birth = $5, place_of_birth = $6, sex = $7, nationality = $8
where tenant_id = $1 and id = $2;

-- name: ProgrammesWithStudents :many
select distinct programme_id from students where tenant_id = $1;

-- name: ListStudents :many
-- Keyset on matricule. programmes: the ones the caller may read.
select s.*, p.family_name, p.given_names
from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = sqlc.arg(tenant_id)
  and s.programme_id = any(sqlc.arg(programmes)::uuid[])
  and (sqlc.narg(status)::text is null or s.status = sqlc.narg(status))
  and (sqlc.narg(faculty_id)::uuid is null or s.faculty_id = sqlc.narg(faculty_id))
  and (sqlc.narg(programme_id)::uuid is null or s.programme_id = sqlc.narg(programme_id))
  and (sqlc.narg(level)::int is null or s.level = sqlc.narg(level))
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
  and (sqlc.narg(after)::text is null or s.matricule > sqlc.narg(after))
order by s.matricule
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: CountStudents :many
-- The records table's counts per status, faculty, programme and level, under the same scope and
-- search as ListStudents: the tabs, the filter options and the total all come from it.
select s.status, s.faculty_id, s.programme_id, s.level, count(*)::int as n
from students s join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where s.tenant_id = sqlc.arg(tenant_id)
  and s.programme_id = any(sqlc.arg(programmes)::uuid[])
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
group by s.status, s.faculty_id, s.programme_id, s.level;

-- name: StudentUsesFile :one
select (exists (select 1 from document_submissions d where d.tenant_id = sqlc.arg(tenant_id) and d.student_id = sqlc.arg(student_id) and d.file_id = sqlc.arg(file_id))
    or exists (select 1 from record_corrections c where c.tenant_id = sqlc.arg(tenant_id) and c.student_id = sqlc.arg(student_id) and c.proof_file_id = sqlc.arg(file_id))
    or exists (select 1 from status_change_requests r where r.tenant_id = sqlc.arg(tenant_id) and r.student_id = sqlc.arg(student_id) and r.evidence_file_id = sqlc.arg(file_id)))::boolean;

-- ---------- documents (S-03) ----------

-- name: InsertRequirement :exec
insert into document_requirements (id, tenant_id, code, name_en, name_fr, required, active, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9);

-- name: GetRequirementForUpdate :one
select * from document_requirements where tenant_id = $1 and id = $2 for update;

-- name: GetRequirement :one
select * from document_requirements where tenant_id = $1 and id = $2;

-- name: UpdateRequirement :execrows
update document_requirements set name_en = $3, name_fr = $4, required = $5, active = $6, version = $7, updated_at = $8
where tenant_id = $1 and id = $2 and version = $7 - 1;

-- name: ListRequirements :many
select * from document_requirements where tenant_id = sqlc.arg(tenant_id) and (sqlc.arg(all_rows)::bool or active) order by code;

-- name: GetSubmissionFor :one
select * from document_submissions where tenant_id = $1 and student_id = $2 and requirement_id = $3 for update;

-- name: GetSubmissionForUpdate :one
select * from document_submissions where tenant_id = $1 and id = $2 for update;

-- name: InsertSubmission :exec
insert into document_submissions (id, tenant_id, student_id, requirement_id, file_id, status, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $8);

-- name: UpdateSubmission :execrows
update document_submissions set file_id = $3, status = $4, reviewed_by = $5, reviewed_at = $6, reject_reason = $7,
  version = $8, updated_at = $9
where tenant_id = $1 and id = $2 and version = $8 - 1;

-- name: ListSubmissionsOf :many
select * from document_submissions where tenant_id = $1 and student_id = $2;

-- name: ListSubmissionQueue :many
-- Oldest first. programmes: the ones the caller may review.
select d.*, s.matricule, s.programme_id, p.family_name, p.given_names, r.code as requirement_code, r.name_en, r.name_fr
from document_submissions d
join students s on s.tenant_id = d.tenant_id and s.id = d.student_id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
join document_requirements r on r.tenant_id = d.tenant_id and r.id = d.requirement_id
where d.tenant_id = sqlc.arg(tenant_id) and d.status = 'uploaded' and s.programme_id = any(sqlc.arg(programmes)::uuid[])
order by d.updated_at, d.id
limit sqlc.arg(row_limit);

-- ---------- record corrections (S-04) ----------

-- name: InsertCorrection :exec
insert into record_corrections (id, tenant_id, student_id, field, old_value, new_value, reason, proof_file_id, status,
  requested_by, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12);

-- name: GetCorrectionForUpdate :one
select * from record_corrections where tenant_id = $1 and id = $2 for update;

-- name: UpdateCorrection :execrows
update record_corrections set new_value = $3, proof_file_id = $4, status = $5, decided_by = $6, decided_at = $7, note = $8,
  version = $9, updated_at = $10
where tenant_id = $1 and id = $2 and version = $9 - 1;

-- name: ListCorrections :many
select c.* from record_corrections c
join students s on s.tenant_id = c.tenant_id and s.id = c.student_id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where c.tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(student_id)::uuid is null or c.student_id = sqlc.narg(student_id))
  and (sqlc.narg(status)::text is null or c.status = sqlc.narg(status))
  and (sqlc.narg(field)::text is null or c.field = sqlc.narg(field))
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
order by c.created_at desc, c.id desc
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: CountCorrections :many
-- The corrections queue's counts per status and field, under the same search as ListCorrections.
select c.status, c.field, count(*)::int as n from record_corrections c
join students s on s.tenant_id = c.tenant_id and s.id = c.student_id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where c.tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
group by c.status, c.field;

-- ---------- status changes (S-05, A-14) ----------

-- name: InsertStatusRequest :exec
insert into status_change_requests (id, tenant_id, student_id, kind, reason, effective_on, until_on, evidence_file_id,
  to_programme_id, to_curriculum_id, to_level, status, requested_by, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15);

-- name: GetStatusRequestForUpdate :one
select * from status_change_requests where tenant_id = $1 and id = $2 for update;

-- name: UpdateStatusRequest :execrows
update status_change_requests set reason = $3, effective_on = $4, until_on = $5, evidence_file_id = $6, status = $7,
  decided_by = $8, decided_at = $9, decision_note = $10, recorded_by = $11, recorded_at = $12, version = $13, updated_at = $14
where tenant_id = $1 and id = $2 and version = $13 - 1;

-- name: ListStatusRequests :many
select r.* from status_change_requests r
join students s on s.tenant_id = r.tenant_id and s.id = r.student_id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where r.tenant_id = sqlc.arg(tenant_id)
  and s.programme_id = any(sqlc.arg(programmes)::uuid[])
  and (sqlc.narg(student_id)::uuid is null or r.student_id = sqlc.narg(student_id))
  and (sqlc.narg(status)::text is null or r.status = sqlc.narg(status))
  and (sqlc.narg(kind)::text is null or r.kind = sqlc.narg(kind))
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
order by r.created_at desc, r.id desc
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: CountStatusRequests :many
-- The status changes queue's counts per status and kind, under the same scope and search as
-- ListStatusRequests.
select r.status, r.kind, count(*)::int as n from status_change_requests r
join students s on s.tenant_id = r.tenant_id and s.id = r.student_id
join persons p on p.tenant_id = s.tenant_id and p.id = s.person_id
where r.tenant_id = sqlc.arg(tenant_id)
  and s.programme_id = any(sqlc.arg(programmes)::uuid[])
  and (sqlc.narg(q)::text is null or s.matricule ilike sqlc.narg(q) || '%'
       or p.family_name ilike '%' || sqlc.narg(q) || '%' or p.given_names ilike '%' || sqlc.narg(q) || '%')
group by r.status, r.kind;

-- name: ListStatusRequestsOf :many
select * from status_change_requests where tenant_id = $1 and student_id = $2 order by created_at desc, id desc limit 50;
