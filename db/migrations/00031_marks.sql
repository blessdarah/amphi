-- +goose Up
-- M13 CA & marks entry and the A-19 review chain (PRD Wave 2 §M13, Lecturer Flows L-13 to L-15,
-- Admin Flows A-19, Paper P5-19). One marks sheet per offering (an offering is one group of a
-- course): CA items marked on their own scale, whose maxima add up to the CA weight, an exam
-- out of the exam weight, and a total out of 100 that is computed, never typed (BR-ASSESS-008).
-- The lecturers enter marks; the HOD then the Dean approve, and nobody who entered marks on a
-- sheet approves it (BR-ACCESS-001, BR-ASSESS-010).
-- Marks are whole tenths (7.5 = 75): one decimal at most, exact arithmetic.
-- Numbered 28: 27 is taken by admissions on another branch.

create table marks_sheets (
  id             uuid not null,
  tenant_id      uuid not null,
  offering_id    uuid not null,
  semester_id    uuid not null,
  course_id      uuid not null,
  department_id  uuid not null,
  faculty_id     uuid not null,
  course_code    text not null,
  group_code     text not null,
  ca_weight      int  not null check (ca_weight between 0 and 100), -- copied when the sheet is opened (BR-FND-013)
  exam_weight    int  not null check (exam_weight between 0 and 100 and ca_weight + exam_weight = 100),
  status         text not null check (status in ('draft', 'at_hod', 'at_dean', 'approved')),
  return_comment text not null default '', -- the last return, shown to the lecturers
  submitted_by   uuid,
  submitted_at   timestamptz,
  approved_at    timestamptz,
  version        int  not null default 1,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, offering_id)
);
create index marks_sheets_status on marks_sheets (tenant_id, semester_id, status);
select enable_tenant_rls('marks_sheets');

create table marks_items (          -- the CA columns: "Test /10"
  tenant_id  uuid not null,
  sheet_id   uuid not null,
  code       text not null,          -- short, unique in the sheet: TEST, TP, PROJ
  name       text not null,
  max_tenths int  not null check (max_tenths > 0 and max_tenths <= 1000), -- tenths of a mark: 100 = /10
  position   int  not null,
  primary key (tenant_id, sheet_id, code),
  foreign key (tenant_id, sheet_id) references marks_sheets (tenant_id, id) on delete cascade
);
select enable_tenant_rls('marks_items');

create table marks_cells (          -- one mark: a CA item, or the exam (item = '')
  tenant_id  uuid not null,
  sheet_id   uuid not null,
  student_id uuid not null,
  item       text not null,          -- '' = the exam
  tenths     int  check (tenths >= 0), -- tenths of a mark (7.5 = 75); null with a flag
  flag       text check (flag in ('ABS', 'EXC')), -- absent, excused: never a blank (BR-ASSESS-009)
  entered_by uuid not null,
  entered_at timestamptz not null,
  primary key (tenant_id, sheet_id, student_id, item),
  foreign key (tenant_id, sheet_id) references marks_sheets (tenant_id, id) on delete cascade,
  check ((tenths is null) <> (flag is null))
);
select enable_tenant_rls('marks_cells');

create table marks_entrants (       -- everyone who ever entered a mark on the sheet: never its approver
  tenant_id uuid not null,
  sheet_id  uuid not null,
  user_id   uuid not null,
  primary key (tenant_id, sheet_id, user_id),
  foreign key (tenant_id, sheet_id) references marks_sheets (tenant_id, id) on delete cascade
);
select enable_tenant_rls('marks_entrants');

create table marks_decisions (      -- the review history: submit, route, approve, return
  id         uuid not null,
  tenant_id  uuid not null,
  sheet_id   uuid not null,
  stage      text not null check (stage in ('lecturer', 'hod', 'dean')),
  outcome    text not null check (outcome in ('submitted', 'routed', 'approved', 'returned')),
  decided_by uuid,
  decided_at timestamptz not null,
  comment    text not null default '',
  primary key (tenant_id, id),
  foreign key (tenant_id, sheet_id) references marks_sheets (tenant_id, id) on delete cascade
);
create index marks_decisions_sheet on marks_decisions (tenant_id, sheet_id, decided_at);
select enable_tenant_rls('marks_decisions');

-- +goose Down
drop table marks_decisions, marks_entrants, marks_cells, marks_items, marks_sheets;
