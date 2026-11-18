-- +goose Up
-- Web app sign-in (ADR-003 §9): the authorization-code flow against the school's Keycloak
-- realm, then a server-side session behind an HttpOnly cookie. Only hashes of the cookie and
-- state values are stored, so a database read can't be replayed as a sign-in.

-- A sign-in in progress: from the redirect to Keycloak until it comes back (10 minutes at most).
create table web_sign_ins (
  state_hash    bytea not null,               -- sha256 of the state parameter
  tenant_id     uuid not null,
  code_verifier text not null,                -- PKCE
  nonce         text not null,
  return_to     text not null check (return_to like '/%'),
  expires_at    timestamptz not null,
  primary key (tenant_id, state_hash)
);
select enable_tenant_rls('web_sign_ins');

-- A signed-in browser. Idle sessions end after idle_timeout; every session ends at expires_at.
create table web_sessions (
  id_hash      bytea not null,                -- sha256 of the cookie value
  tenant_id    uuid not null,
  user_id      uuid not null,
  csrf_token   text not null,                 -- sent back by forms and htmx (X-CSRF-Token)
  id_token     text not null,                 -- id_token_hint for Keycloak sign-out
  created_at   timestamptz not null,
  last_seen_at timestamptz not null,
  expires_at   timestamptz not null,
  primary key (tenant_id, id_hash),
  foreign key (tenant_id, user_id) references users (tenant_id, id) on delete cascade
);
create index web_sessions_user on web_sessions (tenant_id, user_id);
select enable_tenant_rls('web_sessions');


-- +goose Down
drop table web_sessions, web_sign_ins;
