-- +goose Up
-- M15 Deliberations & results, A-20 Jury and publication (Admin Flows A-20, Lecturer Flows
-- L-19). One deliberation per cohort (a semester's registered students of one programme and
-- level). It opens only once every marks sheet of the cohort is approved (BR-ASSESS-012). The
-- Dean convenes a jury whose membership ends on a set date (BR-ACCESS-004). The system proposes
-- an outcome per student from the academic rules (A-08); the jury records any outcome that
-- differs from the proposal with a reason (BR-ASSESS-013). Raw marks stay on the sheets. The
-- president signs the minutes, which freezes the results, and the Registrar publishes them,
-- never someone who approved one of the sheets (BR-ACCESS-002).

create table deliberations (
  id           uuid not null,
  tenant_id    uuid not null,
  semester_id  uuid not null,
  programme_id uuid not null,
  level        int  not null,
  faculty_id   uuid not null,
  status       text not null check (status in ('open', 'signed', 'published')),
  ends_on      date not null,          -- the jury's membership ends after this day (BR-ACCESS-004)
  convened_by  uuid not null,
  convened_at  timestamptz not null,
  minutes      text not null default '', -- the president's notes, signed with the results
  signed_by    uuid,
  signed_at    timestamptz,
  published_by uuid,
  published_at timestamptz,
  version      int  not null default 1,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, semester_id, programme_id, level),
  check ((status = 'open') = (signed_at is null)),
  check ((status = 'published') = (published_at is not null))
);
create index deliberations_status on deliberations (tenant_id, status);
select enable_tenant_rls('deliberations');

create table deliberation_members (
  tenant_id       uuid not null,
  deliberation_id uuid not null,
  user_id         uuid not null,
  president       bool not null,
  primary key (tenant_id, deliberation_id, user_id),
  foreign key (tenant_id, deliberation_id) references deliberations (tenant_id, id) on delete cascade
);
create unique index deliberation_members_president on deliberation_members (tenant_id, deliberation_id) where president;
select enable_tenant_rls('deliberation_members');

create table deliberation_decisions (  -- an outcome the jury set apart from the proposal (BR-ASSESS-013)
  tenant_id       uuid not null,
  deliberation_id uuid not null,
  student_id      uuid not null,
  outcome         text not null check (outcome in ('pass', 'compensated', 'resit', 'repeat', 'deferred')),
  reason          text not null check (reason <> ''),
  decided_by      uuid not null,
  decided_at      timestamptz not null,
  primary key (tenant_id, deliberation_id, student_id),
  foreign key (tenant_id, deliberation_id) references deliberations (tenant_id, id) on delete cascade
);
select enable_tenant_rls('deliberation_decisions');

create table deliberation_results (    -- frozen when the minutes are signed: what is published
  tenant_id       uuid not null,
  deliberation_id uuid not null,
  student_id      uuid not null,
  attempted       int  not null,
  earned          int  not null,
  gpa             double precision,     -- already rounded under the rules; null: no graded course
  proposal        text not null,
  outcome         text not null check (outcome in ('pass', 'compensated', 'resit', 'repeat', 'deferred')),
  reason          text not null default '',
  decided_by      uuid,
  courses         jsonb not null,       -- each course line: sheet, credits, total, grade, outcome
  primary key (tenant_id, deliberation_id, student_id),
  foreign key (tenant_id, deliberation_id) references deliberations (tenant_id, id) on delete cascade
);
create index deliberation_results_student on deliberation_results (tenant_id, student_id);
select enable_tenant_rls('deliberation_results');

-- +goose Down
drop table deliberation_results, deliberation_decisions, deliberation_members, deliberations;
