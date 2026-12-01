-- +goose Up
-- M15 grade appeals (A-21, Paper P5-21): a student's appeal against one published course grade,
-- recorded by the Registry within the window after publication (BR-ASSESS-014), sent to the Dean,
-- who may ask a second marker (never one of the course's markers, BR-ACCESS-001) and upholds or
-- changes the grade. A change rewrites the student's published semester and is logged for good.

create table grade_appeals (
  id              uuid not null,
  tenant_id       uuid not null,
  reference       text not null,          -- APL-2027-000031
  student_id      uuid not null,
  deliberation_id uuid not null,          -- the published results appealed
  semester_id     uuid not null,
  faculty_id      uuid not null,
  offering_id     uuid not null,
  sheet_id        uuid not null,
  course_code     text not null,
  published_total int  not null check (published_total between 0 and 1000), -- tenths, as published
  published_grade text not null,
  reason          text not null,          -- the student's words
  status          text not null check (status in ('filed', 'at_dean', 'second_marking', 'upheld', 'changed', 'declined')),
  filed_by        uuid not null,
  filed_at        timestamptz not null,
  sent_by         uuid,
  sent_at         timestamptz,
  marker_id       uuid,                   -- the second marker
  mark_by         date,
  blind           boolean not null default true,
  marker_note     text not null default '',
  assigned_by     uuid,
  assigned_at     timestamptz,
  second_exam     int check (second_exam >= 0), -- tenths of the exam
  second_total    int check (second_total between 0 and 1000),
  marked_at       timestamptz,
  decided_by      uuid,
  decided_at      timestamptz,
  new_total       int check (new_total between 0 and 1000),
  new_grade       text not null default '',
  decision        text not null default '', -- why: upheld, changed or declined
  version         int  not null,
  created_at      timestamptz not null,
  updated_at      timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, reference),
  check ((status = 'changed') = (new_total is not null))
);
-- one appeal in progress per student and course
create unique index grade_appeals_open on grade_appeals (tenant_id, student_id, offering_id)
  where status in ('filed', 'at_dean', 'second_marking');
create index grade_appeals_semester on grade_appeals (tenant_id, semester_id, status);
create index grade_appeals_marker on grade_appeals (tenant_id, marker_id) where status = 'second_marking';
select enable_tenant_rls('grade_appeals');

create table appeal_counters (           -- APL-<year>-<n>: the next number of each year
  tenant_id  uuid not null,
  year       int  not null,
  next_value int  not null,
  primary key (tenant_id, year)
);
select enable_tenant_rls('appeal_counters');

create table grade_changes (             -- every published grade changed or confirmed: never edited
  id              uuid not null,
  tenant_id       uuid not null,
  student_id      uuid not null,
  deliberation_id uuid not null,
  semester_id     uuid not null,
  faculty_id      uuid not null,
  offering_id     uuid not null,
  course_code     text not null,
  kind            text not null check (kind in ('changed', 'upheld')),
  appeal_id       uuid,
  from_total      int  not null,
  from_grade      text not null,
  to_total        int  not null,
  to_grade        text not null,
  from_gpa        double precision,
  to_gpa          double precision,
  from_outcome    text not null,
  to_outcome      text not null,
  reason          text not null,
  decided_by      uuid not null,
  decided_at      timestamptz not null,
  primary key (tenant_id, id)
);
create index grade_changes_semester on grade_changes (tenant_id, semester_id, decided_at desc);
create index grade_changes_student on grade_changes (tenant_id, student_id);
select enable_tenant_rls('grade_changes');

-- +goose Down
drop table grade_changes, appeal_counters, grade_appeals;
