-- +goose Up
-- LLD M17 §6. Amounts are whole XAF (bigint).
create table fee_structures (
  id               uuid primary key,
  tenant_id        uuid not null,
  academic_year_id uuid not null,
  programme_id     uuid not null,
  level            int  not null,
  category         text not null,
  version          int  not null,
  status           text not null check (status in ('draft', 'published', 'superseded')),
  published_at     timestamptz,
  unique (tenant_id, id),
  unique (tenant_id, academic_year_id, programme_id, level, category, version),
  foreign key (tenant_id, academic_year_id) references academic_years (tenant_id, id)
);
create unique index one_published_structure on fee_structures
  (tenant_id, academic_year_id, programme_id, level, category) where status = 'published';
select enable_tenant_rls('fee_structures');

create table fee_structure_items (
  tenant_id    uuid not null,
  structure_id uuid not null,
  item_code    text not null,
  amount       bigint not null check (amount >= 0),
  primary key (tenant_id, structure_id, item_code),
  foreign key (tenant_id, structure_id) references fee_structures (tenant_id, id)
);
select enable_tenant_rls('fee_structure_items');

create table fee_structure_instalments (
  tenant_id           uuid not null,
  structure_id        uuid not null,
  seq                 int not null,
  percent             numeric(5, 2) not null,
  due_on              date not null,
  blocks_registration bool not null default false,
  primary key (tenant_id, structure_id, seq),
  foreign key (tenant_id, structure_id) references fee_structures (tenant_id, id)
);
select enable_tenant_rls('fee_structure_instalments');

create table invoices (
  id               uuid primary key,
  tenant_id        uuid not null,
  student_id       uuid not null,
  academic_year_id uuid not null,
  kind             text not null default 'tuition',
  structure_id     uuid not null,
  status           text not null check (status in ('issued', 'partially_paid', 'paid', 'waived')),
  total            bigint not null,
  version          int not null default 1,
  issued_at        timestamptz not null,
  unique (tenant_id, id),
  unique (tenant_id, student_id, academic_year_id, kind),
  foreign key (tenant_id, student_id) references students (tenant_id, id),
  foreign key (tenant_id, academic_year_id) references academic_years (tenant_id, id),
  foreign key (tenant_id, structure_id) references fee_structures (tenant_id, id)
);
select enable_tenant_rls('invoices');

create table invoice_lines (
  tenant_id  uuid not null,
  invoice_id uuid not null,
  item_code  text not null,
  amount     bigint not null,
  primary key (tenant_id, invoice_id, item_code),
  foreign key (tenant_id, invoice_id) references invoices (tenant_id, id)
);
select enable_tenant_rls('invoice_lines');

create table invoice_instalments (
  tenant_id           uuid not null,
  invoice_id          uuid not null,
  seq                 int not null,
  amount              bigint not null,
  due_on              date not null,
  blocks_registration bool not null,
  primary key (tenant_id, invoice_id, seq),
  foreign key (tenant_id, invoice_id) references invoices (tenant_id, id)
);
create index overdue_scan on invoice_instalments (tenant_id, due_on) where blocks_registration;
select enable_tenant_rls('invoice_instalments');

create table invoice_allocations (               -- append-only
  tenant_id    uuid not null,
  invoice_id   uuid not null,
  payment_id   uuid not null,
  seq          int not null,
  amount       bigint not null check (amount > 0),
  allocated_at timestamptz not null,
  primary key (tenant_id, invoice_id, payment_id, seq),
  foreign key (tenant_id, invoice_id) references invoices (tenant_id, id)
);
select enable_tenant_rls('invoice_allocations');
revoke update, delete on invoice_allocations from unisys_app;

create table waivers (
  id           uuid primary key,
  tenant_id    uuid not null,
  invoice_id   uuid not null,
  sponsor      text not null,
  reason       text not null,
  amount       bigint not null check (amount > 0),
  status       text not null check (status in ('requested', 'approved', 'rejected')),
  requested_by uuid not null,
  approved_by  uuid,
  check (approved_by is null or approved_by <> requested_by),
  foreign key (tenant_id, invoice_id) references invoices (tenant_id, id)
);
select enable_tenant_rls('waivers');

create table holds (
  id          uuid primary key,
  tenant_id   uuid not null,
  student_id  uuid not null,
  kind        text not null check (kind in ('registration', 'documents', 'results')),
  source_type text not null,
  source_ref  text not null,                   -- '<invoiceId>:<seq>'
  status      text not null check (status in ('active', 'lifted')),
  placed_at   timestamptz not null,
  lifted_at   timestamptz,
  foreign key (tenant_id, student_id) references students (tenant_id, id)
);
create unique index one_active_hold on holds (tenant_id, student_id, kind, source_type, source_ref) where status = 'active';
create index active_holds on holds (tenant_id, student_id) where status = 'active';
select enable_tenant_rls('holds');

-- +goose Down
drop table holds, waivers, invoice_allocations, invoice_instalments, invoice_lines, invoices,
  fee_structure_instalments, fee_structure_items, fee_structures;
