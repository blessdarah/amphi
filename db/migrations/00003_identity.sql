-- +goose Up
-- ADR-006: a Person has one User account per tenant; roles come and go (role_assignments).
create table persons (
  id             uuid primary key,
  tenant_id      uuid not null,
  family_name    text not null,
  given_names    text not null,
  date_of_birth  date not null,
  place_of_birth text,
  sex            text,
  nationality    text,
  created_at     timestamptz not null default now(),
  unique (tenant_id, id)
);
select enable_tenant_rls('persons');

create table users (
  id           uuid primary key,
  tenant_id    uuid not null,
  person_id    uuid not null,
  oidc_subject text not null,                 -- `sub` from the tenant's OIDC issuer
  locale       text check (locale in ('en', 'fr')),
  status       text not null default 'active' check (status in ('active', 'disabled')),
  created_at   timestamptz not null default now(),
  unique (tenant_id, id),
  unique (tenant_id, oidc_subject),
  unique (tenant_id, person_id),
  foreign key (tenant_id, person_id) references persons (tenant_id, id)
);
select enable_tenant_rls('users');

alter table role_assignments
  add constraint role_assignments_user_fk foreign key (tenant_id, user_id) references users (tenant_id, id);

-- +goose Down
alter table role_assignments drop constraint role_assignments_user_fk;
drop table users, persons;
