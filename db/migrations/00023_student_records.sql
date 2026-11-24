-- +goose Up
-- M06 student records (A-13, A-14, S-01 to S-05, LLD M06): the matriculation ready list, files
-- (ADR-011), required documents, record corrections and status changes.

alter table students
  add column origin text not null default 'matriculated' check (origin in ('matriculated', 'migrated')),
  add column entry_year int,
  add column phone_verified boolean not null default false;

-- The ready list. Admissions (M05) isn't built: the registrar fills this list, and M05 will
-- feed it later. A candidate's id becomes students.application_id, so a batch can be retried.
create table admission_candidates (
  id                    uuid not null,
  tenant_id             uuid not null,
  reference             text not null check (length(reference) between 1 and 40),
  family_name           text not null check (length(family_name) between 1 and 100),
  given_names           text not null check (length(given_names) between 1 and 100),
  date_of_birth         date not null,
  place_of_birth        text not null default '',
  sex                   text not null default '' check (sex in ('', 'female', 'male')),
  nationality           text not null default '',
  email                 text not null,
  phone                 text not null default '',
  programme_id          uuid not null,
  curriculum_version_id uuid not null,
  level                 int  not null,
  category              text not null,
  entry_year            int  not null check (entry_year between 2000 and 2100),
  status                text not null default 'ready' check (status in ('ready', 'matriculated', 'removed')),
  matricule             text,          -- reserved at the first attempt, so a retry keeps it
  student_id            uuid,
  last_error            text not null default '',
  created_by            uuid not null,
  version               int  not null default 1,
  created_at            timestamptz not null,
  updated_at            timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, reference),
  check ((status = 'matriculated') = (student_id is not null))
);
create unique index admission_candidates_ready_email on admission_candidates (tenant_id, lower(email)) where status = 'ready';
create unique index admission_candidates_matricule on admission_candidates (tenant_id, matricule) where matricule is not null;
create index admission_candidates_list on admission_candidates (tenant_id, status, reference);
select enable_tenant_rls('admission_candidates');

-- What a student studied before a transfer or a re-admission: past results keep their programme.
create table student_programme_history (
  id                    uuid not null,
  tenant_id             uuid not null,
  student_id            uuid not null,
  kind                  text not null check (kind in ('transfer', 'readmission')),
  programme_id          uuid not null,
  curriculum_version_id uuid not null,
  faculty_id            uuid not null,
  level                 int  not null,
  reason                text not null default '',
  recorded_by           uuid not null,
  recorded_at           timestamptz not null,
  primary key (tenant_id, id),
  foreign key (tenant_id, student_id) references students (tenant_id, id)
);
create index student_programme_history_student on student_programme_history (tenant_id, student_id, recorded_at desc);
select enable_tenant_rls('student_programme_history');

-- ADR-011: metadata only; the bytes are in the private object store.
create table files (
  id           uuid not null,
  tenant_id    uuid not null,
  owner_id     uuid not null,
  purpose      text not null check (purpose in ('document', 'evidence')),
  object_key   text not null,
  file_name    text not null check (length(file_name) between 1 and 200),
  content_type text not null check (content_type in ('application/pdf', 'image/jpeg', 'image/png')),
  size_bytes   bigint not null check (size_bytes > 0),
  status       text not null default 'requested' check (status in ('requested', 'uploaded', 'clean', 'infected', 'abandoned')),
  created_at   timestamptz not null,
  uploaded_at  timestamptz,
  primary key (tenant_id, id),
  unique (tenant_id, object_key)
);
create index files_owner on files (tenant_id, owner_id, created_at desc);
select enable_tenant_rls('files');

create table document_requirements (
  id         uuid not null,
  tenant_id  uuid not null,
  code       text not null check (code ~ '^[a-z][a-z0-9_]{1,39}$'),
  name_en    text not null check (length(name_en) between 1 and 200),
  name_fr    text not null check (length(name_fr) between 1 and 200),
  required   boolean not null default true,
  active     boolean not null default true,
  version    int not null default 1,
  created_at timestamptz not null,
  updated_at timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, code)
);
select enable_tenant_rls('document_requirements');

create table document_submissions (
  id             uuid not null,
  tenant_id      uuid not null,
  student_id     uuid not null,
  requirement_id uuid not null,
  file_id        uuid not null,
  status         text not null check (status in ('uploaded', 'accepted', 'rejected')),
  reviewed_by    uuid,
  reviewed_at    timestamptz,
  reject_reason  text not null default '' check (length(reject_reason) <= 500),
  version        int not null default 1,
  created_at     timestamptz not null,
  updated_at     timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, student_id, requirement_id),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, requirement_id) references document_requirements (tenant_id, id),
  foreign key (tenant_id, file_id) references files (tenant_id, id)
);
create index document_submissions_queue on document_submissions (tenant_id, updated_at) where status = 'uploaded';
select enable_tenant_rls('document_submissions');

-- S-04: a correction to a locked field. The record changes only when the registrar approves.
create table record_corrections (
  id            uuid not null,
  tenant_id     uuid not null,
  student_id    uuid not null,
  field         text not null check (field in ('family_name', 'given_names', 'date_of_birth', 'place_of_birth', 'sex', 'nationality')),
  old_value     text not null default '',
  new_value     text not null check (length(new_value) between 1 and 200),
  reason        text not null default '' check (length(reason) <= 500),
  proof_file_id uuid not null,
  status        text not null default 'submitted' check (status in ('submitted', 'needs_info', 'approved', 'rejected')),
  requested_by  uuid not null,
  decided_by    uuid,
  decided_at    timestamptz,
  note          text not null default '' check (length(note) <= 500),
  version       int not null default 1,
  created_at    timestamptz not null,
  updated_at    timestamptz not null,
  primary key (tenant_id, id),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, proof_file_id) references files (tenant_id, id)
);
create unique index record_corrections_one_open on record_corrections (tenant_id, student_id, field) where status in ('submitted', 'needs_info');
create index record_corrections_list on record_corrections (tenant_id, status, created_at);
select enable_tenant_rls('record_corrections');

-- State Machines 3.8: submitted → approved (Vice-Dean) → recorded (Registrar).
create table status_change_requests (
  id                uuid not null,
  tenant_id         uuid not null,
  student_id        uuid not null,
  kind              text not null check (kind in ('defer', 'withdraw', 'return', 'suspend', 'reinstate', 'exclude', 'transfer')),
  reason            text not null check (length(reason) between 1 and 500),
  effective_on      date not null,
  until_on          date,
  evidence_file_id  uuid,
  to_programme_id   uuid,
  to_curriculum_id  uuid,
  to_level          int,
  status            text not null default 'submitted' check (status in ('submitted', 'returned', 'approved', 'rejected', 'recorded', 'cancelled')),
  requested_by      uuid not null,
  decided_by        uuid,
  decided_at        timestamptz,
  decision_note     text not null default '' check (length(decision_note) <= 500),
  recorded_by       uuid,
  recorded_at       timestamptz,
  version           int not null default 1,
  created_at        timestamptz not null,
  updated_at        timestamptz not null,
  primary key (tenant_id, id),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, evidence_file_id) references files (tenant_id, id),
  check (until_on is null or until_on > effective_on),
  check ((kind = 'transfer') = (to_programme_id is not null))
);
create unique index status_change_one_open on status_change_requests (tenant_id, student_id) where status in ('submitted', 'returned', 'approved');
create index status_change_list on status_change_requests (tenant_id, status, created_at);
select enable_tenant_rls('status_change_requests');

-- +goose Down
drop table status_change_requests, record_corrections, document_submissions, document_requirements, files,
  student_programme_history, admission_candidates;
alter table students drop column phone_verified, drop column entry_year, drop column origin;
