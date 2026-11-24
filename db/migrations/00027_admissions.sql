-- +goose Up
-- M05 Admissions (LLD M05, Admin Flows A-12, A-25, A-27, State Machines §3.1–3.3): an intake
-- (campaign) offers programmes; a person signs up, applies once per intake, uploads documents
-- and submits; an admissions officer records the form fee, vets, scores and decides per
-- programme; the Dean of each faculty approves the faculty's admission list; letters make
-- offers; an accepted offer whose acceptance fee is recorded hands the person to M06's ready
-- list (admission_candidates, with person_id: matriculation reuses their account, ADR-006).

-- People who signed up to apply: the address their login and letters go to (one per school).
create table applicants (
  tenant_id  uuid not null,
  person_id  uuid not null,
  user_id    uuid not null,
  email      text not null check (length(email) between 3 and 254),
  phone      text not null default '',
  locale     text not null default 'en' check (locale in ('en', 'fr')),
  version    int  not null default 1,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  primary key (tenant_id, person_id),
  unique (tenant_id, user_id),
  foreign key (tenant_id, person_id) references persons (tenant_id, id),
  foreign key (tenant_id, user_id) references users (tenant_id, id)
);
create unique index applicants_email on applicants (tenant_id, lower(email));
select enable_tenant_rls('applicants');

create table admission_intakes (
  id               uuid not null,
  tenant_id        uuid not null,
  code             text not null check (code ~ '^[A-Z0-9][A-Z0-9-]{1,39}$'),
  name_en          text not null check (length(name_en) between 1 and 120),
  name_fr          text not null check (length(name_fr) between 1 and 120),
  academic_year_id uuid not null,
  opens_on         date not null,
  closes_on        date not null,
  list_due_on      date not null,
  letters_by       date not null,
  accept_by        date not null,
  waitlist_hours   int  not null default 72 check (waitlist_hours between 1 and 720),
  max_choices      int  not null default 3 check (max_choices between 1 and 3),
  form_fee         bigint not null default 0 check (form_fee >= 0),       -- XAF
  acceptance_fee   bigint not null default 0 check (acceptance_fee >= 0), -- XAF
  documents        jsonb not null default '[]',                           -- [{key, labelEn, labelFr, required}]
  status           text not null default 'draft' check (status in ('draft', 'open', 'closed', 'archived')),
  created_by       uuid not null,
  version          int  not null default 1,
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, code),
  foreign key (tenant_id, academic_year_id) references academic_years (tenant_id, id),
  check (opens_on < closes_on and closes_on <= list_due_on and list_due_on <= letters_by and letters_by <= accept_by)
);
select enable_tenant_rls('admission_intakes');

create table admission_intake_programmes (
  tenant_id      uuid not null,
  intake_id      uuid not null,
  programme_id   uuid not null,
  places         int  not null check (places > 0),
  route          text not null check (route in ('on_file', 'concours', 'on_file_interview')),
  requirement_en text not null default '',
  requirement_fr text not null default '',
  exam_on        date,
  primary key (tenant_id, intake_id, programme_id),
  foreign key (tenant_id, intake_id) references admission_intakes (tenant_id, id) on delete cascade,
  foreign key (tenant_id, programme_id) references programmes (tenant_id, id)
);
select enable_tenant_rls('admission_intake_programmes');

-- APP-YYYY-NNNNN, one sequence per school and year.
create table admission_number_sequences (
  tenant_id  uuid not null,
  year       int  not null,
  next_value bigint not null default 1,
  primary key (tenant_id, year)
);
select enable_tenant_rls('admission_number_sequences');

create table applications (
  id                    uuid not null,
  tenant_id             uuid not null,
  intake_id             uuid not null,
  number                text not null,
  person_id             uuid not null,
  user_id               uuid not null,
  status                text not null default 'draft' check (status in ('draft', 'submitted', 'in_vetting', 'needs_info',
                          'shortlisted', 'waitlisted', 'not_admitted', 'admitted', 'withdrawn')),
  family_name           text not null default '',
  given_names           text not null default '',
  date_of_birth         date,
  place_of_birth        text not null default '',
  sex                   text not null default '' check (sex in ('', 'female', 'male')),
  nationality           text not null default '',
  email                 text not null default '',
  phone                 text not null default '',
  exam                  jsonb,          -- {kind, series, session, centre, subjects: [{name, grade}], average}
  route                 text check (route in ('on_file', 'concours', 'on_file_interview')),
  score                 numeric(5,2) check (score between 0 and 100),
  score_note            text not null default '',
  flagged               boolean not null default false,
  flag_reason           text not null default '',
  fee_ref               text not null default '',
  fee_paid_on           date,
  fee_recorded_by       uuid,
  decision_programme_id uuid,
  decision_reason       text not null default '',
  decided_by            uuid,
  decided_at            timestamptz,
  info_deadline         timestamptz,
  letter_sent_at        timestamptz,
  submitted_at          timestamptz,
  withdrawn_at          timestamptz,
  version               int  not null default 1,
  created_at            timestamptz not null default now(),
  updated_at            timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, number),
  unique (tenant_id, intake_id, person_id),           -- one application per person per intake
  foreign key (tenant_id, intake_id) references admission_intakes (tenant_id, id),
  foreign key (tenant_id, person_id) references persons (tenant_id, id),
  foreign key (tenant_id, user_id) references users (tenant_id, id)
);
create index applications_queue on applications (tenant_id, intake_id, status, submitted_at);
create index applications_person on applications (tenant_id, person_id);
select enable_tenant_rls('applications');

create table application_choices (
  tenant_id      uuid not null,
  application_id uuid not null,
  rank           int  not null check (rank between 1 and 3),
  programme_id   uuid not null,
  primary key (tenant_id, application_id, rank),
  unique (tenant_id, application_id, programme_id),
  foreign key (tenant_id, application_id) references applications (tenant_id, id) on delete cascade,
  foreign key (tenant_id, programme_id) references programmes (tenant_id, id)
);
create index application_choices_programme on application_choices (tenant_id, programme_id);
select enable_tenant_rls('application_choices');

create table application_documents (
  tenant_id      uuid not null,
  application_id uuid not null,
  key            text not null,
  file_id        uuid not null,
  status         text not null default 'uploaded' check (status in ('uploaded', 'verified', 'rejected')),
  reason         text not null default '',
  deadline       timestamptz,
  reviewed_by    uuid,
  reviewed_at    timestamptz,
  uploaded_at    timestamptz not null,
  primary key (tenant_id, application_id, key),
  foreign key (tenant_id, application_id) references applications (tenant_id, id) on delete cascade
);
select enable_tenant_rls('application_documents');

-- One row per intake and faculty, created when the list is first sent; round counts re-sends.
create table admission_lists (
  id              uuid not null,
  tenant_id       uuid not null,
  intake_id       uuid not null,
  faculty_id      uuid not null,
  round           int  not null default 1,
  status          text not null check (status in ('pending', 'returned', 'approved')),
  sent_by         uuid not null,
  sent_at         timestamptz not null,
  decided_by      uuid,
  decided_at      timestamptz,
  comment         text not null default '',
  letters_sent_at timestamptz,
  version         int  not null default 1,
  primary key (tenant_id, id),
  unique (tenant_id, intake_id, faculty_id),
  foreign key (tenant_id, intake_id) references admission_intakes (tenant_id, id),
  foreign key (tenant_id, faculty_id) references org_units (tenant_id, id)
);
select enable_tenant_rls('admission_lists');

create table admission_offers (
  id             uuid not null,
  tenant_id      uuid not null,
  application_id uuid not null,
  programme_id   uuid not null,
  kind           text not null check (kind in ('list', 'waitlist')),
  status         text not null default 'made' check (status in ('made', 'accepted', 'declined', 'lapsed', 'paid')),
  deadline       timestamptz not null,
  responded_at   timestamptz,
  fee_ref        text not null default '',
  paid_on        date,
  recorded_by    uuid,
  version        int  not null default 1,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, application_id) references applications (tenant_id, id),
  foreign key (tenant_id, programme_id) references programmes (tenant_id, id)
);
-- At most one live offer per application.
create unique index admission_offers_live on admission_offers (tenant_id, application_id) where status in ('made', 'accepted');
create index admission_offers_programme on admission_offers (tenant_id, programme_id, status);
select enable_tenant_rls('admission_offers');

-- M06's ready list learns who the candidate is: matriculation reuses their person and user.
alter table admission_candidates add column person_id uuid;
alter table admission_candidates
  add constraint admission_candidates_person_fk foreign key (tenant_id, person_id) references persons (tenant_id, id);

-- +goose Down
alter table admission_candidates drop constraint admission_candidates_person_fk;
alter table admission_candidates drop column person_id;
drop table admission_offers, admission_lists, application_documents, application_choices, applications,
  admission_number_sequences, admission_intake_programmes, admission_intakes, applicants;
