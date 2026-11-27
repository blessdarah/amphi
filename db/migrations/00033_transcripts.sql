-- +goose Up
-- M16 Transcripts & certificates, A-21 first slice (Admin Flows A-21, Paper P5-21). The
-- Registrar records a request for a transcript or an attestation and issues it. Issuing is
-- refused while a hold blocks the student's transcripts (BR-FIN-002, the M17 hold gate). Every
-- issued document freezes what it says and carries a unique verification code, checkable without
-- login; a reissue revokes the document it replaces (BR-LIFE-006).

create table document_requests (
  id           uuid not null,
  tenant_id    uuid not null,
  student_id   uuid not null,
  kind         text not null check (kind in ('transcript', 'attestation')),
  copies       int  not null check (copies between 1 and 10),
  language     text not null check (language in ('en', 'fr')),
  reference    text not null,           -- TR-2027-000418, AT-2027-000211
  status       text not null check (status in ('requested', 'issued', 'cancelled')),
  note         text not null default '', -- what the student needs it for, where it goes
  requested_by uuid not null,
  requested_at timestamptz not null,
  decided_by   uuid,
  decided_at   timestamptz,
  cancel_reason text not null default '',
  document_id  uuid,
  version      int  not null default 1,
  primary key (tenant_id, id),
  unique (tenant_id, reference),
  check ((status = 'issued') = (document_id is not null))
);
create index document_requests_status on document_requests (tenant_id, status, requested_at);
create index document_requests_student on document_requests (tenant_id, student_id);
select enable_tenant_rls('document_requests');

create table document_counters (       -- reference numbers per kind and year
  tenant_id  uuid not null,
  prefix     text not null,
  year       int  not null,
  next_value int  not null,
  primary key (tenant_id, prefix, year)
);
select enable_tenant_rls('document_counters');

create table official_documents (
  id          uuid not null,
  tenant_id   uuid not null,
  kind        text not null check (kind in ('transcript', 'attestation')),
  student_id  uuid not null,
  request_id  uuid not null,
  code        text not null,             -- the verification code behind the QR (BR-LIFE-006)
  status      text not null check (status in ('valid', 'revoked')),
  content     jsonb not null,            -- what it says, frozen when issued
  issued_by   uuid not null,
  issued_at   timestamptz not null,
  revoked_at  timestamptz,
  revoked_by  uuid,
  revoke_reason text not null default '',
  replaced_by uuid,                      -- the reissue that revoked it
  primary key (tenant_id, id),
  unique (tenant_id, code),
  check ((status = 'revoked') = (revoked_at is not null))
);
create index official_documents_student on official_documents (tenant_id, student_id, issued_at);
select enable_tenant_rls('official_documents');

-- +goose Down
drop table official_documents, document_counters, document_requests;
