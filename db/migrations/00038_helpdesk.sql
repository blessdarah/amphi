-- +goose Up
-- M27 Requests & helpdesk, first slice (PRD Wave 3 M27, Student Flows S-25, Admin Flows A-36,
-- State Machines 8.1, BR-OPS-001; Paper "University System · Admin" Phase 8). A student raises
-- a request in a category; the category says which office answers (the role that handles it, at
-- the student's faculty or department or for the whole school), who late requests go to, and
-- the response target. The office picks it up, replies, asks the student, resolves it; the head
-- of the office reassigns late ones. Late, and closed after the reopen period, are read from the
-- dates, not stored.

create table helpdesk_categories (
  id           uuid not null,
  tenant_id    uuid not null,
  name_en      text not null,
  name_fr      text not null,
  office       text not null check (office in ('registry', 'bursary', 'faculty', 'department', 'it', 'facilities',
                                               'student_affairs', 'library', 'other')),
  handler_role text not null,                  -- the role that answers, e.g. registrar, faculty_officer
  head_role    text not null,                  -- who late requests go to, e.g. registrar, dean
  scope        text not null check (scope in ('institution', 'faculty', 'department')),
  target_days  int  not null check (target_days between 1 and 60),
  reopen_days  int  not null check (reopen_days between 0 and 30),
  gate         text not null default '',       -- the gate whose "Need help?" opens it: registration, fees …
  position     int  not null default 0,        -- the order students see
  active       boolean not null default true,
  version      int  not null default 1,
  created_at   timestamptz not null,
  updated_at   timestamptz not null,
  primary key (tenant_id, id)
);
create unique index helpdesk_categories_gate on helpdesk_categories (tenant_id, gate) where gate <> '' and active;
select enable_tenant_rls('helpdesk_categories');

create table helpdesk_requests (
  id             uuid not null,
  tenant_id      uuid not null,
  reference      text not null,                -- HLP-2026-000731
  student_id     uuid not null,
  category_id    uuid not null,
  subject        text not null,
  faculty_id     uuid not null,                -- the student's, when raised: where the office is
  department_id  uuid not null,
  status         text not null check (status in ('open', 'in_progress', 'waiting', 'resolved', 'closed', 'withdrawn')),
  owner_id       uuid,                         -- the staff member who picked it up
  context        jsonb not null default '{}',  -- what the gate said when it sent the student here
  raised_by      uuid not null,
  raised_at      timestamptz not null,
  target_at      timestamptz not null,         -- moves on by the time spent waiting on the student
  paused_at      timestamptz,                  -- waiting on the student since
  first_reply_at timestamptz,
  resolved_at    timestamptz,
  closed_at      timestamptz,
  version        int  not null default 1,
  primary key (tenant_id, id),
  unique (tenant_id, reference),
  check ((status = 'waiting') = (paused_at is not null)),
  foreign key (tenant_id, category_id) references helpdesk_categories (tenant_id, id)
);
create index helpdesk_requests_status on helpdesk_requests (tenant_id, status, target_at);
create index helpdesk_requests_student on helpdesk_requests (tenant_id, student_id, raised_at);
create index helpdesk_requests_category on helpdesk_requests (tenant_id, category_id, status);
select enable_tenant_rls('helpdesk_requests');

create table helpdesk_messages (
  id         uuid not null,
  tenant_id  uuid not null,
  request_id uuid not null,
  kind       text not null check (kind in ('message', 'note', 'event')), -- note: staff only; event: what happened
  author_id  uuid,                             -- null for the system
  from_staff boolean not null,
  body       text not null default '',
  event      text not null default '',         -- raised, picked_up, asked, resolved, reopened, reassigned, rerouted …
  at         timestamptz not null,
  primary key (tenant_id, id),
  foreign key (tenant_id, request_id) references helpdesk_requests (tenant_id, id)
);
create index helpdesk_messages_request on helpdesk_messages (tenant_id, request_id, at);
select enable_tenant_rls('helpdesk_messages');

create table helpdesk_counters (
  tenant_id  uuid not null,
  year       int  not null,
  next_value int  not null,
  primary key (tenant_id, year)
);
select enable_tenant_rls('helpdesk_counters');

-- +goose Down
drop table helpdesk_counters, helpdesk_messages, helpdesk_requests, helpdesk_categories;
