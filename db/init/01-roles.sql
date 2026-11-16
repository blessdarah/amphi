-- Local dev only: runs once when the postgres container is created.
-- Three roles (LLD Platform §2): owner runs migrations, app has DML only and no BYPASSRLS,
-- platform reads global tables and the outbox across tenants.
create role unisys_owner    login password 'owner'    nobypassrls;
create role unisys_app      login password 'app'      nobypassrls;
create role unisys_platform login password 'platform' nobypassrls;

create database unisys owner unisys_owner;
\connect unisys
grant usage on schema public to unisys_app, unisys_platform;
