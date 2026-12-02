-- +goose Up
-- M16 transcripts after a grade change (A-21, Paper P5-21 issue modal: "If a grade changes later,
-- this code shows superseded and the student gets a free reissue"): an issued transcript whose
-- semester's results change is superseded (its verification code says so) and its request is due a
-- free reissue, which the Registry makes with the existing Reissue (BR-LIFE-006).

alter table official_documents drop constraint official_documents_status_check;
alter table official_documents add constraint official_documents_status_check check (status in ('valid', 'superseded', 'revoked'));
alter table official_documents add column superseded_at timestamptz;
alter table official_documents add constraint official_documents_superseded_check check (status <> 'superseded' or superseded_at is not null); -- a revoked one keeps when it was superseded

alter table document_requests add column reissue_due boolean not null default false;
create index document_requests_reissue_due on document_requests (tenant_id, requested_at) where reissue_due;

-- +goose Down
drop index document_requests_reissue_due;
alter table document_requests drop column reissue_due;
update official_documents set status = 'valid' where status = 'superseded';
alter table official_documents drop constraint official_documents_superseded_check;
alter table official_documents drop column superseded_at;
alter table official_documents drop constraint official_documents_status_check;
alter table official_documents add constraint official_documents_status_check check (status in ('valid', 'revoked'));
