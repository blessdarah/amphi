-- +goose Up
-- M17 second slice (LLD M17 §10.1): invoices issued on enrolment, account credit, late
-- penalties, fee-hold settings, the overdue job, one-off waivers, scholarship schemes and awards.

-- Penalties and hold settings belong to a structure (Paper P2-09) and are snapshotted onto each
-- invoice at issue, like the lines. penalty_amount is whole XAF (flat) or basis points (percent:
-- 500 = 5 %); no penalty when it is null.
alter table fee_structures
  add column penalty_amount     bigint check (penalty_amount > 0),
  add column penalty_type       text check (penalty_type in ('flat', 'percent')),
  add column penalty_after_days int check (penalty_after_days between 0 and 365),
  add column penalty_mode       text check (penalty_mode in ('per_instalment', 'once')),
  add column penalty_cap        bigint check (penalty_cap > 0),
  add column hold_grace_days    int not null default 0 check (hold_grace_days between 0 and 365),
  add column hold_ignore_below  bigint not null default 0 check (hold_ignore_below >= 0),
  add column hold_blocks        text[] not null default '{registration}',
  add column hold_lift_roles    text[] not null default '{bursar}',
  add column hold_reasons       text[] not null default '{}',
  add constraint fee_structures_penalty check (
    (penalty_amount is null and penalty_type is null and penalty_after_days is null and penalty_mode is null and penalty_cap is null)
    or (penalty_amount is not null and penalty_type is not null and penalty_after_days is not null and penalty_mode is not null)),
  add constraint fee_structures_hold_blocks check (
    hold_blocks <@ array['registration', 'results', 'transcripts', 'exams', 'hall']::text[]);

alter table invoices
  add column penalty_amount     bigint,
  add column penalty_type       text check (penalty_type in ('flat', 'percent')),
  add column penalty_after_days int,
  add column penalty_mode       text check (penalty_mode in ('per_instalment', 'once')),
  add column penalty_cap        bigint,
  add column hold_grace_days    int not null default 0,
  add column hold_ignore_below  bigint not null default 0,
  add column hold_blocks        text[] not null default '{registration}',
  add column hold_lift_roles    text[] not null default '{bursar}',
  add column hold_reasons       text[] not null default '{}',
  -- what was paid beyond the net amount after a later discount or waiver, moved to credit
  add column credited           bigint not null default 0 check (credited >= 0),
  add column updated_at         timestamptz not null default now();
create index invoices_year on invoices (tenant_id, academic_year_id, status);

-- Lines: charges from the structure, scholarship discounts (negative), their reversal when an
-- award is revoked, and late penalties. item_code stays the key: penalty:<seq> (or penalty for
-- "once"), scholarship:<awardId>, scholarship_reversal:<awardId>, so each is added once.
alter table invoice_lines
  add column kind     text not null default 'charge' check (kind in ('charge', 'discount', 'reversal', 'penalty')),
  add column label    text not null default '',
  add column seq      int,
  add column ref_id   uuid,
  add column added_at timestamptz;

-- InstalmentOverdue is published once per instalment.
alter table invoice_instalments add column overdue_at timestamptz;

-- An allocation comes from a payment or from the student's credit (payment_id is then the
-- credit ledger entry).
alter table invoice_allocations
  add column source text not null default 'payment' check (source in ('payment', 'credit'));

-- Account credit (LLD M17 §10, decided 24 Nov 2026): append-only. + overpayment or money freed
-- on an invoice by a later discount or waiver; − used by an invoice. A student's credit is the sum.
create table student_credits (
  id          uuid primary key,
  tenant_id   uuid not null,
  student_id  uuid not null,
  amount      bigint not null check (amount <> 0),
  kind        text not null check (kind in ('overpayment', 'invoice_excess', 'applied')),
  source_ref  text not null,               -- payment id, '<invoiceId>:<version>', invoice id
  invoice_id  uuid,
  created_at  timestamptz not null,
  unique (tenant_id, kind, source_ref),
  foreign key (tenant_id, student_id) references students (tenant_id, id)
);
create index student_credits_student on student_credits (tenant_id, student_id);
select enable_tenant_rls('student_credits');
revoke update, delete on student_credits from unisys_app;

-- Students the enrolment event found no published structure for: the Bursar's "students
-- without an invoice", issued later. The row goes when the invoice is issued.
create table fee_invoice_gaps (
  tenant_id        uuid not null,
  student_id       uuid not null,
  academic_year_id uuid not null,
  programme_id     uuid not null,
  level            int  not null,
  category         text not null,
  reason           text not null check (reason in ('no_structure')),
  recorded_at      timestamptz not null,
  primary key (tenant_id, student_id, academic_year_id),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, academic_year_id) references academic_years (tenant_id, id)
);
select enable_tenant_rls('fee_invoice_gaps');

-- One-off waivers: which lines they cover, a fixed amount or a percentage of those lines, and
-- the Bursar's decision. Whoever requested it can't decide it (BR-ACCESS-021, proposed).
alter table waivers
  add column student_id    uuid,
  add column lines         text[] not null default '{}',
  add column percent_bp    int check (percent_bp between 1 and 10000),
  add column requested_at  timestamptz not null default now(),
  add column decided_by    uuid,
  add column decided_at    timestamptz,
  add column reject_reason text not null default '',
  add column version       int not null default 1,
  add constraint waivers_decider check (decided_by is null or decided_by <> requested_by);
create index waivers_pending on waivers (tenant_id, requested_at) where status = 'requested';
create index waivers_invoice on waivers (tenant_id, invoice_id);

-- Scholarship schemes (Paper P2-11): the Bursar drafts, the Vice-Chancellor approves.
-- value: basis points (percent), whole XAF (fixed), 0 (full). CGPA is stored in hundredths and
-- checked after results (M15).
create table scholarship_schemes (
  id            uuid primary key,
  tenant_id     uuid not null,
  code          text not null check (code ~ '^[A-Z0-9][A-Z0-9-]{1,19}$'),
  name          text not null check (length(name) between 2 and 120),
  type          text not null check (type in ('percent', 'fixed', 'full')),
  value         bigint not null check (value >= 0),
  items         text[] not null,
  min_level     int check (min_level between 100 and 900),
  max_level     int check (max_level between 100 and 900),
  faculty_ids   uuid[] not null default '{}',
  programme_ids uuid[] not null default '{}',
  categories    text[] not null default '{}',
  sex           text not null default '' check (sex in ('', 'female', 'male')),
  min_cgpa      int check (min_cgpa between 0 and 400),
  renewal       text not null default 'none' check (renewal in ('none', 'yearly', 'yearly_cgpa')),
  budget_cap    bigint check (budget_cap > 0),
  funded_by     text not null default '' check (length(funded_by) <= 120),  -- '' = the university
  status        text not null check (status in ('draft', 'pending', 'active', 'archived')),
  return_reason text not null default '',
  created_by    uuid not null,
  submitted_by  uuid,
  submitted_at  timestamptz,
  approved_by   uuid,
  approved_at   timestamptz,
  archived_at   timestamptz,
  version       int not null default 1,
  created_at    timestamptz not null,
  updated_at    timestamptz not null,
  unique (tenant_id, id),
  unique (tenant_id, code),
  check (approved_by is null or approved_by <> submitted_by)
);
select enable_tenant_rls('scholarship_schemes');

-- A Dean's batch of nominations for one scheme and year.
create table scholarship_nominations (
  id               uuid primary key,
  tenant_id        uuid not null,
  scheme_id        uuid not null,
  academic_year_id uuid not null,
  faculty_id       uuid not null,
  note             text not null default '' check (length(note) <= 2000),
  nominated_by     uuid not null,
  nominated_at     timestamptz not null,
  unique (tenant_id, id),
  foreign key (tenant_id, scheme_id) references scholarship_schemes (tenant_id, id),
  foreign key (tenant_id, academic_year_id) references academic_years (tenant_id, id)
);
select enable_tenant_rls('scholarship_nominations');

create table scholarship_awards (
  id                  uuid primary key,
  tenant_id           uuid not null,
  scheme_id           uuid not null,
  nomination_id       uuid not null,
  academic_year_id    uuid not null,
  student_id          uuid not null,
  amount              bigint not null check (amount >= 0),   -- the discount: estimated, then as applied
  over_budget         bool not null default false,
  status              text not null check (status in ('nominated', 'approved', 'rejected', 'revoked')),
  nominated_by        uuid not null,
  decided_by          uuid,
  decided_at          timestamptz,
  reject_reason       text not null default '',
  revoke_requested_by uuid,
  revoke_requested_at timestamptz,
  revoke_reason       text not null default '',
  revoked_by          uuid,
  revoked_at          timestamptz,
  invoice_id          uuid,
  version             int not null default 1,
  created_at          timestamptz not null,
  unique (tenant_id, id),
  check (decided_by is null or decided_by <> nominated_by),
  foreign key (tenant_id, nomination_id) references scholarship_nominations (tenant_id, id),
  foreign key (tenant_id, scheme_id) references scholarship_schemes (tenant_id, id),
  foreign key (tenant_id, student_id) references students (tenant_id, id)
);
create unique index one_live_award on scholarship_awards (tenant_id, scheme_id, academic_year_id, student_id)
  where status in ('nominated', 'approved');
create index scholarship_awards_student on scholarship_awards (tenant_id, student_id, academic_year_id);
create index scholarship_awards_scheme on scholarship_awards (tenant_id, scheme_id, academic_year_id, status);
select enable_tenant_rls('scholarship_awards');

-- +goose Down
drop table scholarship_awards, scholarship_nominations, scholarship_schemes, fee_invoice_gaps, student_credits;
drop index waivers_invoice;
drop index waivers_pending;
alter table waivers
  drop constraint waivers_decider,
  drop column version, drop column reject_reason, drop column decided_at, drop column decided_by,
  drop column requested_at, drop column percent_bp, drop column lines, drop column student_id;
alter table invoice_allocations drop column source;
alter table invoice_instalments drop column overdue_at;
alter table invoice_lines drop column added_at, drop column ref_id, drop column seq, drop column label, drop column kind;
drop index invoices_year;
alter table invoices
  drop column updated_at, drop column credited, drop column hold_reasons, drop column hold_lift_roles, drop column hold_blocks,
  drop column hold_ignore_below, drop column hold_grace_days, drop column penalty_cap, drop column penalty_mode,
  drop column penalty_after_days, drop column penalty_type, drop column penalty_amount;
alter table fee_structures
  drop constraint fee_structures_hold_blocks, drop constraint fee_structures_penalty,
  drop column hold_reasons, drop column hold_lift_roles, drop column hold_blocks, drop column hold_ignore_below,
  drop column hold_grace_days, drop column penalty_cap, drop column penalty_mode, drop column penalty_after_days,
  drop column penalty_type, drop column penalty_amount;
