-- +goose Up
-- ADR-004: the worker's dispatcher claims due events, runs their subscribers, then records the
-- outcome. No transaction stays open across handlers, so a claim is a lease:
-- next_attempt_at is when an event may next be claimed, both while a worker holds it (the lease)
-- and after a failure (the backoff). If a worker dies, its events simply become due again.
alter table outbox_events add column next_attempt_at timestamptz not null default now();

-- The claim's scan: live events, oldest first.
create index outbox_due on outbox_events (occurred_at, id)
  where delivered_at is null and not dead_lettered;
-- "Is an earlier event of this aggregate still undelivered?" (order within an aggregate).
create index outbox_pending_aggregate on outbox_events (tenant_id, aggregate_id, aggregate_seq)
  where delivered_at is null;

-- The dispatcher works across tenants as unisys_platform. It may change delivery state only:
-- the grant is per column, so it can never alter an event's type, payload or tenant.
grant update (delivered_at, attempts, last_error, dead_lettered, next_attempt_at)
  on outbox_events to unisys_platform;
create policy platform_dispatch on outbox_events for update to unisys_platform
  using (true) with check (true);

-- +goose Down
drop policy platform_dispatch on outbox_events;
revoke update (delivered_at, attempts, last_error, dead_lettered, next_attempt_at)
  on outbox_events from unisys_platform;
drop index outbox_pending_aggregate;
drop index outbox_due;
alter table outbox_events drop column next_attempt_at;
