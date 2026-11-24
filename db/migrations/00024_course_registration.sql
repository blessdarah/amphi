-- +goose Up
-- M07 course registration (LLD M07, Admin Flows A-15 and A-17, Student Flows S-10 and S-11,
-- BR-LIFE-002 to 005, BR-FND-009). Offerings say which courses run in a semester, in which
-- groups, for how many students and who teaches them; the department's HOD drafts them and the
-- Dean approves. Students register only on approved offerings, final on submit, then change
-- them during add/drop.

-- Offerings: one row per course group in a semester, owned by the course's department.
create table offerings (
  id             uuid not null,
  tenant_id      uuid not null,
  semester_id    uuid not null,
  course_id      uuid not null,
  department_id  uuid not null,     -- the course's owning department (scope checks)
  group_code     text not null check (group_code ~ '^[A-Z0-9]{1,8}$'),
  course_code    text not null,     -- copied when created, like curriculum entries
  title_en       text not null,
  title_fr       text not null,
  credits        int  not null check (credits between 1 and 30),
  capacity       int  check (capacity between 1 and 5000), -- null: no limit
  seats_taken    int  not null default 0 check (seats_taken >= 0),
  status         text not null check (status in ('draft', 'submitted', 'approved', 'returned', 'withdrawn')),
  return_comment text not null default '',
  submitted_by   uuid,
  submitted_at   timestamptz,
  decided_by     uuid,
  decided_at     timestamptz,
  version        int  not null default 1,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, semester_id) references semesters (tenant_id, id),
  foreign key (tenant_id, course_id) references courses (tenant_id, id),
  unique (tenant_id, semester_id, course_id, group_code),
  check (capacity is null or seats_taken <= capacity)
);
create index offerings_department on offerings (tenant_id, semester_id, department_id, status);
create index offerings_course on offerings (tenant_id, semester_id, course_id) where status = 'approved';
select enable_tenant_rls('offerings');

create table offering_lecturers (     -- staff, by person id
  tenant_id   uuid not null,
  offering_id uuid not null,
  person_id   uuid not null,
  primary key (tenant_id, offering_id, person_id),
  foreign key (tenant_id, offering_id) references offerings (tenant_id, id) on delete cascade
);
create index offering_lecturers_person on offering_lecturers (tenant_id, person_id);
select enable_tenant_rls('offering_lecturers');

-- Weekly slots, used for clash checks until timetabling (M09, A-16) takes over.
create table offering_slots (
  tenant_id   uuid not null,
  offering_id uuid not null,
  day         int  not null check (day between 1 and 7),  -- 1 = Monday
  starts_at   time not null,
  ends_at     time not null,
  primary key (tenant_id, offering_id, day, starts_at),
  foreign key (tenant_id, offering_id) references offerings (tenant_id, id) on delete cascade,
  check (ends_at > starts_at)
);
select enable_tenant_rls('offering_slots');

-- Registrations: one per student and semester, created lazily on the student's first visit
-- (no batch job at window opening). Programme, department, faculty and level are copied at
-- creation for the progress board.
create table registrations (
  id             uuid not null,
  tenant_id      uuid not null,
  student_id     uuid not null,
  semester_id    uuid not null,
  programme_id   uuid not null,
  department_id  uuid not null,
  faculty_id     uuid not null,
  level          int  not null,
  status         text not null check (status in ('draft', 'registered')),
  credit_min     int  not null,
  credit_max     int  not null,
  reference      text,              -- REG-2026S1-000412, set on submit
  registered_at  timestamptz,
  version        int  not null default 1,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, student_id, semester_id),
  unique (tenant_id, reference),
  foreign key (tenant_id, semester_id) references semesters (tenant_id, id),
  check ((status = 'registered') = (reference is not null))
);
create index registrations_board on registrations (tenant_id, semester_id, programme_id, level, status);
select enable_tenant_rls('registrations');

create table registration_lines (
  tenant_id       uuid not null,
  registration_id uuid not null,
  offering_id     uuid not null,
  course_id       uuid not null,
  credits         int  not null,
  kind            text not null check (kind in ('required', 'carry_over', 'elective')),
  locked          bool not null,
  added_at        timestamptz not null default now(),
  primary key (tenant_id, registration_id, offering_id),
  unique (tenant_id, registration_id, course_id),   -- no course twice
  foreign key (tenant_id, registration_id) references registrations (tenant_id, id) on delete cascade,
  foreign key (tenant_id, offering_id) references offerings (tenant_id, id)
);
create index registration_lines_offering on registration_lines (tenant_id, offering_id);  -- class lists
select enable_tenant_rls('registration_lines');

create table registration_changes (    -- the add/drop log, append-only
  id              uuid not null,
  tenant_id       uuid not null,
  registration_id uuid not null,
  added           uuid[] not null,
  dropped         uuid[] not null,
  credits_after   int  not null,
  changed_by      uuid not null,
  changed_at      timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, registration_id) references registrations (tenant_id, id)
);
create index registration_changes_registration on registration_changes (tenant_id, registration_id, changed_at);
select enable_tenant_rls('registration_changes');
revoke update, delete on registration_changes from unisys_app;

create table registration_counters (   -- reference numbers per semester
  tenant_id   uuid not null,
  semester_id uuid not null,
  next_value  int  not null,
  primary key (tenant_id, semester_id)
);
select enable_tenant_rls('registration_counters');

-- Exceptions (A-17): a student asks, the right person decides. Late registration: the
-- Registrar lets one student register after the window closed, until a date. Over-credit:
-- the HOD raises one student's credit maximum for the semester (BR-LIFE-004).
create table registration_exceptions (
  id            uuid not null,
  tenant_id     uuid not null,
  student_id    uuid not null,
  semester_id   uuid not null,
  department_id uuid not null,      -- the student's programme's department (HOD scope)
  kind          text not null check (kind in ('late', 'over_credit')),
  status        text not null check (status in ('pending', 'approved', 'refused')),
  reason        text not null,
  credits       int  check (credits between 1 and 60),  -- over_credit: the maximum asked for
  until_on      date,                                   -- late: set on approval
  requested_by  uuid not null,
  requested_at  timestamptz not null,
  decided_by    uuid,
  decided_at    timestamptz,
  decision_note text not null default '',
  version       int  not null default 1,
  primary key (tenant_id, id),
  foreign key (tenant_id, semester_id) references semesters (tenant_id, id),
  check ((kind = 'over_credit') = (credits is not null)),
  check (kind = 'late' or until_on is null)
);
create unique index registration_exceptions_one_pending on registration_exceptions (tenant_id, student_id, semester_id, kind)
  where status = 'pending';
create index registration_exceptions_queue on registration_exceptions (tenant_id, semester_id, kind, status);
select enable_tenant_rls('registration_exceptions');

-- +goose Down
drop table registration_exceptions, registration_counters, registration_changes, registration_lines, registrations,
  offering_slots, offering_lecturers, offerings;
