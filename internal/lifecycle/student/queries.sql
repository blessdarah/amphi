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
