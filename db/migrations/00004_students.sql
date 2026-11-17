-- +goose Up
-- Calendar stub (foundation M01 owns academic years; only what S-06 needs for now).
create table academic_years (
  id         uuid primary key,
  tenant_id  uuid not null,
  code       text not null,                    -- '2026/27'
  starts_on  date not null,
  ends_on    date not null,
  check (ends_on > starts_on),
  unique (tenant_id, id),
  unique (tenant_id, code)
);
select enable_tenant_rls('academic_years');

-- LLD M06 §5 (documents and status-change requests come with M06).
create table students (
  id                    uuid primary key,
  tenant_id             uuid not null,
  person_id             uuid not null,
  application_id        uuid not null,
  matricule             text not null,
  programme_id          uuid not null,
  curriculum_version_id uuid not null,
  faculty_id            uuid not null,
  level                 int  not null,
  category              text not null,
  status                text not null check (status in ('active', 'deferred', 'suspended', 'withdrawn', 'graduated')),
  phone                 text,
  email                 text,
  address               text,
  emergency_name        text,
  emergency_phone       text,
  version               int  not null default 1,
  created_at            timestamptz not null default now(),
  updated_at            timestamptz not null default now(),
  unique (tenant_id, id),
  unique (tenant_id, matricule),
  unique (tenant_id, person_id),
  unique (tenant_id, application_id),
  foreign key (tenant_id, person_id) references persons (tenant_id, id)
);
create index students_faculty_status on students (tenant_id, faculty_id, status);
select enable_tenant_rls('students');

create table student_year_enrolments (
  tenant_id        uuid not null,
  student_id       uuid not null,
  academic_year_id uuid not null,
  level            int  not null,
  enrolled_at      timestamptz not null,
  primary key (tenant_id, student_id, academic_year_id),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, academic_year_id) references academic_years (tenant_id, id)
);
select enable_tenant_rls('student_year_enrolments');

create table matricule_sequences (
  tenant_id    uuid not null,
  year         int  not null,
  faculty_code text not null,
  next_value   bigint not null default 1,
  primary key (tenant_id, year, faculty_code)
);
select enable_tenant_rls('matricule_sequences');

-- +goose Down
drop table matricule_sequences, student_year_enrolments, students, academic_years;
