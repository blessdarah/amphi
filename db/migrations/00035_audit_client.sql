-- +goose Up
-- Setup → Audit log and Staff accounts (A-04, A-24, Paper P0-04, P6-24).
-- The audit log keeps where each change came from: the client's IP address (after trusted
-- proxies) and its browser, so the log can show "41.202.219.14 · Chrome · Windows". Older
-- entries have neither. A staff account keeps when its owner last signed in.

alter table audit_log add column ip inet, add column user_agent text;

-- The Audit log page reads the whole log newest first, and an actor's own entries.
create index audit_log_recent on audit_log (tenant_id, occurred_at desc, id desc);
create index audit_log_actor on audit_log (tenant_id, actor_id, occurred_at desc);

alter table users add column last_sign_in_at timestamptz;

-- +goose Down
alter table users drop column last_sign_in_at;
drop index audit_log_actor, audit_log_recent;
alter table audit_log drop column user_agent, drop column ip;
