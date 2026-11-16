-- +goose Up
-- Every table with tenant_id: FKs and uniques include tenant_id (ADR-002), then the RLS footer.
create table example (
  id         uuid not null,
  tenant_id  uuid not null,
  version    int  not null default 1,
  created_at timestamptz not null default now(),
  primary key (tenant_id, id)
);
select enable_tenant_rls('example');

-- +goose Down
drop table example;
