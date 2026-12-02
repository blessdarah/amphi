-- +goose Up
-- M15 resit marks (A-21, Paper P5-21): one resit sheet per course on a semester's resit list
-- (BR-ASSESS-005). Its lecturers enter each student's resit mark (or ABS: the first mark stands),
-- submit it, and the HOD approves it, never someone who entered marks (BR-ACCESS-001). Approval
-- records each mark, capped at the rules' cap grade, in the student's published semester, and
-- logs it with the grade changes.

create table resit_sheets (
  id             uuid not null,
  tenant_id      uuid not null,
  semester_id    uuid not null,
  offering_id    uuid not null,
  department_id  uuid not null,
  faculty_id     uuid not null,
  course_code    text not null,
  mode           text not null check (mode in ('replace_exam', 'replace_mark')), -- from the rules when opened
  mark_max       int  not null check (mark_max between 1 and 1000),             -- tenths: the exam's weight, or 100
  cap            text not null default '',                                       -- the cap grade; '': none
  cap_total      int  check (cap_total between 0 and 1000),                      -- the cap grade's lowest mark, tenths
  status         text not null check (status in ('draft', 'submitted', 'approved')),
  return_comment text not null default '',
  opened_by      uuid not null,
  submitted_by   uuid,
  submitted_at   timestamptz,
  approved_by    uuid,
  approved_at    timestamptz,
  version        int  not null,
  created_at     timestamptz not null,
  updated_at     timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, offering_id)
);
create index resit_sheets_semester on resit_sheets (tenant_id, semester_id);
select enable_tenant_rls('resit_sheets');

create table resit_marks (                -- one line per student on the resit list
  tenant_id   uuid not null,
  sheet_id    uuid not null,
  student_id  uuid not null,
  first_total int  not null,              -- tenths, as published
  first_grade text not null,
  ca          int  not null default 0,    -- tenths: the CA carried over (replace_exam)
  tenths      int  check (tenths >= 0),   -- the resit mark as entered
  flag        text check (flag = 'ABS'),  -- absent: the first mark stands
  entered_by  uuid,
  entered_at  timestamptz,
  primary key (tenant_id, sheet_id, student_id),
  foreign key (tenant_id, sheet_id) references resit_sheets (tenant_id, id) on delete cascade,
  check (tenths is null or flag is null)
);
select enable_tenant_rls('resit_marks');

create table resit_entrants (            -- everyone who ever entered or cleared a mark: never its approver
  tenant_id uuid not null,
  sheet_id  uuid not null,
  user_id   uuid not null,
  primary key (tenant_id, sheet_id, user_id),
  foreign key (tenant_id, sheet_id) references resit_sheets (tenant_id, id) on delete cascade
);
select enable_tenant_rls('resit_entrants');

alter table grade_changes drop constraint grade_changes_kind_check;
alter table grade_changes add constraint grade_changes_kind_check check (kind in ('changed', 'upheld', 'resit'));

-- +goose Down
alter table grade_changes drop constraint grade_changes_kind_check;
alter table grade_changes add constraint grade_changes_kind_check check (kind in ('changed', 'upheld'));
drop table resit_entrants, resit_marks, resit_sheets;
