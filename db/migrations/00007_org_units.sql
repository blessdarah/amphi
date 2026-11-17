-- +goose Up
-- M01 organisational structure (PRD Wave 0 §B · State Machines §2.3 · BR-FND-001 to 003).
-- A tree: institution → faculty or school → department. The institution is the implied
-- root, so faculties and schools have no parent. Units are archived, never deleted:
-- students, results and documents keep pointing at them, and codes stay unique.
-- org_closure (00002) holds the ancestor/descendant pairs access checks use; it is
-- maintained in the same transaction as this table.
create table org_units (
  id          uuid not null,
  tenant_id   uuid not null,
  type        text not null check (type in ('faculty', 'school', 'department', 'centre')),
  code        text not null,
  name_en     text not null,
  name_fr     text not null,
  parent_id   uuid,
  status      text not null default 'active' check (status in ('proposed', 'active', 'archived')),
  version     int  not null default 1,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  archived_at timestamptz,
  primary key (tenant_id, id),
  unique (tenant_id, code),
  foreign key (tenant_id, parent_id) references org_units (tenant_id, id),
  check (type <> 'department' or parent_id is not null),
  check (type not in ('faculty', 'school') or parent_id is null)
);
create index org_units_parent on org_units (tenant_id, parent_id, code);
select enable_tenant_rls('org_units');

-- +goose Down
drop table org_units;
