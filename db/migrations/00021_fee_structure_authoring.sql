-- +goose Up
-- A-09 fee structures (US-M17-01, LLD M17 §1): the Bursar drafts, previews and publishes them.
-- `version` stays the structure's number (v1, v2 … per year, programme, level and category);
-- row_version is the optimistic lock. Approved, active and closed (State Machines §1.2) are not
-- stored: they follow from a published structure's academic year.
alter table fee_structures
  add column row_version  int not null default 1,
  add column created_at   timestamptz not null default now(),
  add column updated_at   timestamptz not null default now(),
  add column published_by uuid,
  add constraint fee_structures_level check (level between 100 and 900 and level % 100 = 0),
  add constraint fee_structures_category check (category ~ '^[a-z][a-z0-9_]{1,39}$');

-- One draft at a time for each year, programme, level and category.
create unique index one_draft_structure on fee_structures
  (tenant_id, academic_year_id, programme_id, level, category) where status = 'draft';
create index fee_structures_year on fee_structures (tenant_id, academic_year_id, programme_id, level, category);

alter table fee_structure_instalments
  add constraint fee_structure_instalments_percent check (percent > 0 and percent <= 100),
  add constraint fee_structure_instalments_seq check (seq between 1 and 12);

-- +goose Down
alter table fee_structure_instalments
  drop constraint fee_structure_instalments_seq,
  drop constraint fee_structure_instalments_percent;
drop index fee_structures_year;
drop index one_draft_structure;
alter table fee_structures
  drop constraint fee_structures_category,
  drop constraint fee_structures_level,
  drop column published_by,
  drop column updated_at,
  drop column created_at,
  drop column row_version;
