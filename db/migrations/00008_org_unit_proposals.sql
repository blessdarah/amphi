-- +goose Up
-- New faculties and schools are proposed by the registrar and approved or refused by the
-- Vice-Chancellor (State Machines §2.3). The proposer can't decide on their own proposal.
alter table org_units drop constraint org_units_status_check;
alter table org_units add constraint org_units_status_check
  check (status in ('proposed', 'active', 'archived', 'refused'));
alter table org_units add column proposed_by uuid; -- user who proposed it (faculties and schools)
alter table org_units add column decided_at timestamptz;

-- A refused proposal never became a unit, so its code can be proposed again.
-- Every other unit, archived ones included, keeps its code for good (BR-FND-001).
alter table org_units drop constraint org_units_tenant_id_code_key;
create unique index org_units_code on org_units (tenant_id, code) where status <> 'refused';

-- +goose Down
-- Refused proposals may repeat a code, which the old constraint forbids, so they go.
-- Forced RLS hides every row from the migration role, so lift it for this one statement.
alter table org_units no force row level security;
delete from org_units where status = 'refused';
alter table org_units force row level security;
drop index org_units_code;
alter table org_units add constraint org_units_tenant_id_code_key unique (tenant_id, code);
alter table org_units drop column decided_at;
alter table org_units drop column proposed_by;
alter table org_units drop constraint org_units_status_check;
alter table org_units add constraint org_units_status_check check (status in ('proposed', 'active', 'archived'));
