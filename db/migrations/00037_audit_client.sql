-- +goose Up
-- Setup → Audit log and Staff accounts (A-04, A-24, Paper P0-04, P6-24).
-- The audit log keeps where each change came from: the client's IP address (after trusted
-- proxies) and its browser, so the log can show "41.202.219.14 · Chrome · Windows". Older
-- entries have neither. A staff account keeps when its owner last signed in.

-- Written as 00035 at first; renumbered after 00036 landed first on main. "if not exists" lets a
-- database that already ran it as 00035 run it again harmlessly (then delete its 35 row from
-- goose_db_version).
alter table audit_log add column if not exists ip inet, add column if not exists user_agent text;

-- The Audit log page reads the whole log newest first, and an actor's own entries.
create index if not exists audit_log_recent on audit_log (tenant_id, occurred_at desc, id desc);
create index if not exists audit_log_actor on audit_log (tenant_id, actor_id, occurred_at desc);

alter table users add column if not exists last_sign_in_at timestamptz;

-- +goose Down
alter table users drop column if exists last_sign_in_at;
drop index if exists audit_log_actor, audit_log_recent;
alter table audit_log drop column if exists user_agent, drop column if exists ip;
