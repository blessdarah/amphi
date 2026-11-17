-- +goose Up
-- M03 course bank (PRD Wave 0 · State Machines §2.4 · BR-FND-012 to 015).
-- Deleted courses keep their row so their code can never be reused.
create table courses (
  id                uuid not null,
  tenant_id         uuid not null,
  department_id     uuid not null,             -- org unit (org_closure); M01 will add the org_units table
  code              text not null,
  title_en          text not null,
  title_fr          text not null,
  credits           int  not null check (credits between 1 and 30),
  lecture_hours     int  not null default 0 check (lecture_hours between 0 and 500),
  tutorial_hours    int  not null default 0 check (tutorial_hours between 0 and 500),
  practical_hours   int  not null default 0 check (practical_hours between 0 and 500),
  ca_weight         int  not null check (ca_weight between 0 and 100),
  exam_weight       int  not null check (exam_weight between 0 and 100),
  language          text not null check (language in ('en', 'fr', 'bilingual')),
  description       text not null default '',
  learning_outcomes text[] not null default '{}',
  status            text not null default 'active' check (status in ('active', 'retired', 'deleted')),
  version           int  not null default 1,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now(),
  retired_at        timestamptz,
  primary key (tenant_id, id),
  unique (tenant_id, code),
  check (ca_weight + exam_weight = 100)
);
create index courses_department on courses (tenant_id, department_id, code);
select enable_tenant_rls('courses');

-- +goose Down
drop table courses;
