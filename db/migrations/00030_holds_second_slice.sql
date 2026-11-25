-- +goose Up
-- M17 second slice, holds (LLD M17 § 10.2, Paper P2-09 Fee holds, P3-14 Place hold drawer).
-- kind becomes the hold's origin (fee, documents, discipline, library, other) and blocks says what
-- it stops (registration, results, transcripts, exams, hall). Staff place and lift holds by hand,
-- with a reason; placed_by null means the system placed it. lift_roles are the roles that may lift
-- it by hand (a fee hold also by the Bursar, always). until: the last day a hold is in force (a
-- job lifts it the day after). The one-active-hold-per-(student, kind, source) index stays: it
-- covers the new kinds once the rows below are mapped.

alter table holds drop constraint holds_kind_check;
alter table holds
  add column blocks      text[] not null default '{}',
  add column reason      text   not null default '',  -- a reason code (hold.reason.<code>) or the placer's words; the student sees it
  add column note        text   not null default '',  -- for the record, staff only
  add column placed_by   uuid,                        -- the user; null: the system
  add column lift_roles  text[] not null default '{}',
  add column lifted_by   uuid,                        -- the user; null with lifted_at set: the system
  add column lift_reason text   not null default '',
  add column until       date,
  add column version     int    not null default 1;

-- Today's rows: holds from invoices are fee holds blocking registration; the two other kinds
-- that existed (never placed by any code) keep what they blocked. Forced RLS hides every row from
-- the migration role, so lift it for these statements.
alter table holds no force row level security;
update holds set kind = 'fee', blocks = '{registration}', lift_roles = '{bursar}', reason = 'unpaid_instalment'
where kind = 'registration';
update holds set blocks = '{transcripts}', lift_roles = '{registrar}' where kind = 'documents';
update holds set kind = 'other', blocks = '{results}', lift_roles = '{registrar}' where kind = 'results';
update holds set version = 2 where status = 'lifted';
alter table holds force row level security;

alter table holds
  add constraint holds_kind_check check (kind in ('fee', 'documents', 'discipline', 'library', 'other')),
  add constraint holds_blocks_check check (cardinality(blocks) > 0
    and blocks <@ array['registration', 'results', 'transcripts', 'exams', 'hall']::text[]),
  add constraint holds_lifted_check check ((status = 'lifted') = (lifted_at is not null)),
  add constraint holds_source_check check (source_type in ('invoice_instalment', 'manual'));
alter table holds alter column blocks drop default;

-- the staff list: newest first, by status
create index holds_list on holds (tenant_id, status, placed_at desc);
-- the until job
create index holds_until on holds (tenant_id, until) where status = 'active' and until is not null;

-- +goose Down
drop index holds_until;
drop index holds_list;
alter table holds drop constraint holds_source_check, drop constraint holds_lifted_check,
  drop constraint holds_blocks_check, drop constraint holds_kind_check;
alter table holds no force row level security;
update holds set kind = 'registration' where kind = 'fee';
update holds set kind = 'results' where kind in ('other', 'discipline', 'library');
alter table holds force row level security;
alter table holds drop column blocks, drop column reason, drop column note, drop column placed_by,
  drop column lift_roles, drop column lifted_by, drop column lift_reason, drop column until, drop column version;
alter table holds add constraint holds_kind_check check (kind in ('registration', 'documents', 'results'));
