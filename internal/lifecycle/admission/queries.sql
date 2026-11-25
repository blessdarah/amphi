-- M05 admissions (migration 00027). Every query takes the tenant explicitly; RLS checks it too.

-- ---------- intakes ----------

-- name: InsertIntake :exec
insert into admission_intakes (id, tenant_id, code, name_en, name_fr, academic_year_id, opens_on, closes_on, list_due_on,
  letters_by, accept_by, waitlist_hours, max_choices, form_fee, acceptance_fee, documents, status, created_by, version,
  created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $20);

-- name: GetIntake :one
select * from admission_intakes where tenant_id = $1 and id = $2;

-- name: GetIntakeForUpdate :one
select * from admission_intakes where tenant_id = $1 and id = $2 for update;

-- name: ListIntakes :many
select * from admission_intakes
where tenant_id = @tenant_id and (sqlc.narg('status')::text is null or status = sqlc.narg('status'))
order by opens_on desc, code;

-- name: UpdateIntake :execrows
update admission_intakes set code = $3, name_en = $4, name_fr = $5, academic_year_id = $6, opens_on = $7, closes_on = $8,
  list_due_on = $9, letters_by = $10, accept_by = $11, waitlist_hours = $12, max_choices = $13, form_fee = $14,
  acceptance_fee = $15, documents = $16, status = $17, version = $18, updated_at = $19
where tenant_id = $1 and id = $2 and version = $18 - 1;

-- name: DeleteIntake :execrows
delete from admission_intakes where tenant_id = $1 and id = $2 and version = $3 and status = 'draft';

-- name: IntakeProgrammes :many
select * from admission_intake_programmes where tenant_id = $1 and intake_id = $2 order by programme_id;

-- name: DeleteIntakeProgrammes :exec
delete from admission_intake_programmes where tenant_id = $1 and intake_id = $2;

-- name: InsertIntakeProgramme :exec
insert into admission_intake_programmes (tenant_id, intake_id, programme_id, places, route, requirement_en, requirement_fr, exam_on)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: IntakesDue :many
-- Open intakes whose closing day has passed (the close job).
select id from admission_intakes where tenant_id = $1 and status = 'open' and closes_on < $2;

-- ---------- applicants ----------

-- name: ApplicantEmailTaken :one
select exists (select 1 from applicants where tenant_id = $1 and lower(email) = lower(@email::text));

-- name: InsertPerson :exec
insert into persons (id, tenant_id, family_name, given_names, date_of_birth) values ($1, $2, $3, $4, $5);

-- name: InsertApplicantUser :exec
insert into users (id, tenant_id, person_id, oidc_subject, locale, status, invited_at, invite_expires_at)
values ($1, $2, $3, $4, $5, 'invited', $6, $7);

-- name: GrantApplicantRole :exec
insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by, reason)
values ($1, $2, $3, 'applicant', 'self', $4, $3, 'signed up to apply');

-- name: InsertApplicant :exec
insert into applicants (tenant_id, person_id, user_id, email, phone, locale, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $7);

-- name: GetApplicant :one
select a.*, p.family_name, p.given_names, p.date_of_birth from applicants a
join persons p on p.tenant_id = a.tenant_id and p.id = a.person_id
where a.tenant_id = $1 and a.person_id = $2;

-- name: UpdateApplicant :execrows
update applicants set email = $3, phone = $4, version = $5, updated_at = $6
where tenant_id = $1 and person_id = $2 and version = $5 - 1;

-- name: PersonOfUser :one
select person_id from users where tenant_id = $1 and id = $2;

-- ---------- applications ----------

-- name: NextApplicationNumber :one
insert into admission_number_sequences (tenant_id, year, next_value) values ($1, $2, 2)
on conflict (tenant_id, year) do update set next_value = admission_number_sequences.next_value + 1
returning next_value - 1;

-- name: InsertApplication :exec
insert into applications (id, tenant_id, intake_id, number, person_id, user_id, status, family_name, given_names, date_of_birth,
  email, phone, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14);

-- name: GetApplication :one
select * from applications where tenant_id = $1 and id = $2;

-- name: GetApplicationForUpdate :one
select * from applications where tenant_id = $1 and id = $2 for update;

-- name: ApplicationsOfPerson :many
select * from applications where tenant_id = $1 and person_id = $2 order by created_at desc;

-- name: UpdateApplication :execrows
update applications set status = $3, family_name = $4, given_names = $5, date_of_birth = $6, place_of_birth = $7, sex = $8,
  nationality = $9, email = $10, phone = $11, exam = $12, route = $13, score = $14, score_note = $15, flagged = $16,
  flag_reason = $17, fee_ref = $18, fee_paid_on = $19, fee_recorded_by = $20, decision_programme_id = $21,
  decision_reason = $22, decided_by = $23, decided_at = $24, info_deadline = $25, letter_sent_at = $26, submitted_at = $27,
  withdrawn_at = $28, version = $29, updated_at = $30
where tenant_id = $1 and id = $2 and version = $29 - 1;

-- name: ChoicesOf :many
select application_id, rank, programme_id from application_choices
where tenant_id = $1 and application_id = any(@ids::uuid[]) order by application_id, rank;

-- name: DeleteChoices :exec
delete from application_choices where tenant_id = $1 and application_id = $2;

-- name: InsertChoice :exec
insert into application_choices (tenant_id, application_id, rank, programme_id) values ($1, $2, $3, $4);

-- name: DocumentsOf :many
select * from application_documents where tenant_id = $1 and application_id = any(@ids::uuid[]) order by application_id, key;

-- name: UpsertDocument :exec
insert into application_documents (tenant_id, application_id, key, file_id, status, reason, deadline, reviewed_by, reviewed_at, uploaded_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
on conflict (tenant_id, application_id, key) do update set file_id = excluded.file_id, status = excluded.status,
  reason = excluded.reason, deadline = excluded.deadline, reviewed_by = excluded.reviewed_by,
  reviewed_at = excluded.reviewed_at, uploaded_at = excluded.uploaded_at;

-- name: DeleteDocument :exec
delete from application_documents where tenant_id = $1 and application_id = $2 and key = $3;

-- name: Queue :many
-- The review queue: an intake's applications past draft, optionally only those with a choice in
-- the given programmes (the reader's scope), newest submission last.
select a.* from applications a
where a.tenant_id = @tenant_id and a.intake_id = @intake_id and a.status <> 'draft'
  and (sqlc.narg('statuses')::text[] is null or a.status = any(sqlc.narg('statuses')::text[]))
  and (sqlc.narg('programmes')::uuid[] is null or exists (select 1 from application_choices c
       where c.tenant_id = a.tenant_id and c.application_id = a.id and c.programme_id = any(sqlc.narg('programmes')::uuid[])))
  and (sqlc.narg('programme_id')::uuid is null or exists (select 1 from application_choices c
       where c.tenant_id = a.tenant_id and c.application_id = a.id and c.programme_id = sqlc.narg('programme_id')::uuid))
  and (sqlc.narg('route')::text is null or a.route = sqlc.narg('route'))
  and (sqlc.narg('min_score')::numeric is null or a.score >= sqlc.narg('min_score')::numeric)
  and (sqlc.narg('fee_paid')::boolean is null or (a.fee_paid_on is not null) = sqlc.narg('fee_paid')::boolean)
  and (sqlc.narg('flagged')::boolean is null or a.flagged = sqlc.narg('flagged')::boolean)
  and (sqlc.narg('q')::text is null or a.number ilike sqlc.narg('q') || '%'
       or (a.family_name || ' ' || a.given_names) ilike '%' || sqlc.narg('q') || '%')
  and (sqlc.narg('after')::text is null or a.number > sqlc.narg('after'))
order by a.number
limit @row_limit offset @row_offset;

-- name: IntakeApplications :many
-- Every application of an intake past draft (lists, letters, imports, the board).
select * from applications where tenant_id = $1 and intake_id = $2 and status <> 'draft' order by number;

-- name: ApplicationsByNumber :many
select * from applications where tenant_id = $1 and intake_id = $2 and number = any(@numbers::text[]);

-- name: NeedsInfoExpired :many
select id from applications where tenant_id = $1 and status = 'needs_info' and info_deadline < $2;

-- name: WaitlistedOf :many
select * from applications where tenant_id = $1 and intake_id = $2 and status = 'waitlisted';

-- ---------- lists ----------

-- name: GetListByFaculty :one
select * from admission_lists where tenant_id = $1 and intake_id = $2 and faculty_id = $3;

-- name: GetListByFacultyForUpdate :one
select * from admission_lists where tenant_id = $1 and intake_id = $2 and faculty_id = $3 for update;

-- name: ListsOfIntake :many
select * from admission_lists where tenant_id = $1 and intake_id = $2;

-- name: InsertList :exec
insert into admission_lists (id, tenant_id, intake_id, faculty_id, round, status, sent_by, sent_at, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: UpdateList :execrows
update admission_lists set round = $3, status = $4, sent_by = $5, sent_at = $6, decided_by = $7, decided_at = $8, comment = $9,
  letters_sent_at = $10, version = $11
where tenant_id = $1 and id = $2 and version = $11 - 1;

-- ---------- offers ----------

-- name: InsertOffer :exec
insert into admission_offers (id, tenant_id, application_id, programme_id, kind, status, deadline, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9);

-- name: GetOffer :one
select * from admission_offers where tenant_id = $1 and id = $2;

-- name: GetOfferForUpdate :one
select * from admission_offers where tenant_id = $1 and id = $2 for update;

-- name: UpdateOffer :execrows
update admission_offers set status = $3, responded_at = $4, fee_ref = $5, paid_on = $6, recorded_by = $7, version = $8, updated_at = $9
where tenant_id = $1 and id = $2 and version = $8 - 1;

-- name: OffersOfApplications :many
select * from admission_offers where tenant_id = $1 and application_id = any(@ids::uuid[]) order by created_at;

-- name: OffersOfIntake :many
select o.* from admission_offers o
join applications a on a.tenant_id = o.tenant_id and a.id = o.application_id
where o.tenant_id = $1 and a.intake_id = $2 order by o.created_at;

-- name: OffersDue :many
-- Live offers past their deadline (the lapse job).
select id from admission_offers where tenant_id = $1 and status in ('made', 'accepted') and deadline < $2;

-- name: LockIntakeProgramme :exec
-- Serialises offers into one programme, so two waitlist offers can't both take its last place.
select 1 from admission_intake_programmes where tenant_id = $1 and intake_id = $2 and programme_id = $3 for update;
