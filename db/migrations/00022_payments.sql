-- +goose Up
-- M18 Payments (LLD M18 §6, ADR-007): mobile money, bank slips, statement reconciliation (A-10)
-- and receipts (S-09, ADR-012). Amounts are whole XAF.

create table payments (
  id             uuid not null,
  tenant_id      uuid not null,
  student_id     uuid not null,
  invoice_id     uuid not null,
  instalment_seq int,                        -- null: oldest instalment first (bank payments)
  amount         bigint not null check (amount > 0),
  channel        text not null check (channel in ('mtn_momo', 'orange_money', 'bank_slip')),
  payer_msisdn   text,
  status         text not null check (status in ('initiated', 'pending', 'confirmed', 'failed')),
  provider       text not null,
  provider_ref   text,
  failure_code   text,
  initiated_by   uuid not null,
  confirmed_at   timestamptz,
  check_count    int not null default 0,
  next_check_at  timestamptz,                -- when the status job asks the provider; null: never
  version        int not null default 1,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (id),
  unique (tenant_id, provider, provider_ref),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, invoice_id) references invoices (tenant_id, id)
);
create unique index one_pending_per_instalment on payments (tenant_id, invoice_id, coalesce(instalment_seq, 0))
  where status in ('initiated', 'pending') and channel <> 'bank_slip';
create index payments_student on payments (tenant_id, student_id, created_at desc);
create index payments_to_check on payments (next_check_at) where next_check_at is not null;
select enable_tenant_rls('payments');

-- Callbacks and the status job work before a tenant is known. The platform role sees only
-- which school a payment belongs to and when it is next due a check.
grant select (id, tenant_id, next_check_at) on payments to unisys_platform;
create policy platform_route on payments for select to unisys_platform using (true);

create table payment_callbacks (             -- raw log of verified callbacks, append-only
  id           uuid not null,
  tenant_id    uuid not null,
  payment_id   uuid not null,
  provider     text not null,
  provider_ref text,
  state        text not null,
  body         jsonb not null,
  received_at  timestamptz not null default now(),
  primary key (tenant_id, id),
  foreign key (tenant_id, payment_id) references payments (tenant_id, id)
);
select enable_tenant_rls('payment_callbacks');
revoke update, delete on payment_callbacks from unisys_app;

create table bank_slips (
  id                 uuid not null,
  tenant_id          uuid not null,
  student_id         uuid not null,
  invoice_id         uuid not null,
  bank_code          text not null check (bank_code ~ '^[A-Z0-9_]{2,20}$'),
  branch             text not null default '',
  bank_reference     text not null check (length(bank_reference) between 3 and 64),
  amount             bigint not null check (amount > 0),   -- as typed by the student
  confirmed_amount   bigint check (confirmed_amount > 0),  -- from the bank statement
  paid_on            date not null,
  file_key           text,                                 -- null: created from a statement line
  status             text not null check (status in ('pending', 'confirmed_by_cashier', 'approved', 'rejected')),
  submitted_by       uuid not null,
  confirmed_by       uuid,
  confirmed_at       timestamptz,
  statement_line_ref text,
  approved_by        uuid,
  approved_at        timestamptz,
  reject_reason      text,
  payment_id         uuid,
  version            int not null default 1,
  created_at         timestamptz not null default now(),
  updated_at         timestamptz not null default now(),
  primary key (tenant_id, id),
  unique (tenant_id, bank_code, bank_reference),
  check (approved_by is null or approved_by <> confirmed_by), -- BR-ACCESS-003
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, invoice_id) references invoices (tenant_id, id),
  foreign key (tenant_id, payment_id) references payments (tenant_id, id)
);
create index bank_slips_status on bank_slips (tenant_id, status, created_at);
create index bank_slips_student on bank_slips (tenant_id, student_id, created_at desc);
select enable_tenant_rls('bank_slips');

create table bank_statement_lines (
  id          uuid not null,
  tenant_id   uuid not null,
  bank_code   text not null check (bank_code ~ '^[A-Z0-9_]{2,20}$'),
  reference   text not null check (length(reference) between 3 and 64),
  amount      bigint not null check (amount > 0),
  paid_on     date not null,
  status      text not null check (status in ('unmatched', 'matched', 'external', 'refund_requested')),
  slip_id     uuid,
  note        text not null default '',
  imported_by uuid not null,
  resolved_by uuid,
  imported_at timestamptz not null default now(),
  resolved_at timestamptz,
  version     int not null default 1,
  primary key (tenant_id, id),
  unique (tenant_id, bank_code, reference),
  foreign key (tenant_id, slip_id) references bank_slips (tenant_id, id)
);
create index bank_statement_lines_status on bank_statement_lines (tenant_id, status, paid_on);
select enable_tenant_rls('bank_statement_lines');

create table receipt_counters (
  tenant_id  uuid not null,
  year       int not null,
  next_value bigint not null default 1,
  primary key (tenant_id, year)
);
select enable_tenant_rls('receipt_counters');

create table receipts (                       -- immutable (BR-FIN-003)
  id                uuid not null,
  tenant_id         uuid not null,
  payment_id        uuid not null,
  number            text not null,
  verification_code text not null,
  student_id        uuid not null,
  holder_name       text not null,
  matricule         text not null,
  amount            bigint not null,
  channel           text not null,
  allocations       jsonb not null,
  balance_after     bigint not null,
  status            text not null default 'valid' check (status in ('valid', 'revoked')),
  issued_at         timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, payment_id),
  unique (tenant_id, number),
  unique (tenant_id, verification_code),
  foreign key (tenant_id, payment_id) references payments (tenant_id, id)
);
create index receipts_student on receipts (tenant_id, student_id, issued_at desc);
select enable_tenant_rls('receipts');
revoke delete on receipts from unisys_app;

-- +goose Down
drop table receipts, receipt_counters, bank_statement_lines, bank_slips, payment_callbacks;
drop policy platform_route on payments;
revoke select (id, tenant_id, next_check_at) on payments from unisys_platform;
drop table payments;
