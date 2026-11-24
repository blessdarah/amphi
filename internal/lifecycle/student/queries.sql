-- name: GetStudent :one
select id, person_id, matricule, programme_id, curriculum_version_id, faculty_id, level, category, status, version
from students
where tenant_id = $1 and id = $2;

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
