-- name: GetInvoiceForYear :one
select * from invoices
where tenant_id = $1 and student_id = $2 and academic_year_id = $3 and kind = 'tuition';

-- name: GetInvoiceForYearForUpdate :one
select * from invoices
where tenant_id = $1 and student_id = $2 and academic_year_id = $3 and kind = 'tuition'
for update;

-- name: ListInvoiceLines :many
select invoice_id, item_code, amount, kind, label, seq, ref_id, added_at from invoice_lines
where tenant_id = $1 and invoice_id = any(sqlc.arg(invoice_ids)::uuid[])
order by invoice_id, added_at nulls first, amount desc, item_code;

-- name: ListInvoiceInstalments :many
select invoice_id, seq, amount, due_on, blocks_registration, overdue_at from invoice_instalments
where tenant_id = $1 and invoice_id = any(sqlc.arg(invoice_ids)::uuid[])
order by invoice_id, seq;

-- name: ListInvoiceAllocations :many
select invoice_id, payment_id, seq, amount, allocated_at, source from invoice_allocations
where tenant_id = $1 and invoice_id = any(sqlc.arg(invoice_ids)::uuid[])
order by invoice_id, allocated_at, seq;

-- name: ListApprovedWaivers :many
select invoice_id, id, sponsor, amount, lines from waivers
where tenant_id = $1 and invoice_id = any(sqlc.arg(invoice_ids)::uuid[]) and status = 'approved'
order by invoice_id, decided_at nulls first, id;

-- name: InsertInvoice :exec
insert into invoices (id, tenant_id, student_id, academic_year_id, kind, structure_id, status, total, version, issued_at,
                      penalty_amount, penalty_type, penalty_after_days, penalty_mode, penalty_cap,
                      hold_grace_days, hold_ignore_below, hold_blocks, hold_lift_roles, hold_reasons, credited, updated_at)
values ($1, $2, $3, $4, 'tuition', $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $9);

-- name: InsertInvoiceLine :exec
insert into invoice_lines (tenant_id, invoice_id, item_code, amount, kind, label, seq, ref_id, added_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertInvoiceInstalment :exec
insert into invoice_instalments (tenant_id, invoice_id, seq, amount, due_on, blocks_registration)
values ($1, $2, $3, $4, $5, $6);

-- name: MarkInstalmentOverdue :exec
update invoice_instalments set overdue_at = $4
where tenant_id = $1 and invoice_id = $2 and seq = $3 and overdue_at is null;

-- name: ListYearInvoices :many
select sqlc.embed(i), s.programme_id, s.level, s.category
from invoices i
join fee_structures s on s.tenant_id = i.tenant_id and s.id = i.structure_id
where i.tenant_id = $1 and i.academic_year_id = $2 and i.kind = 'tuition'
order by i.issued_at, i.id;

-- name: OverdueCandidates :many
-- Open invoices with an instalment due before today: the daily job looks at each.
select distinct i.id from invoices i
join invoice_instalments n on n.tenant_id = i.tenant_id and n.invoice_id = i.id
where i.tenant_id = $1 and i.status in ('issued', 'partially_paid') and n.due_on < sqlc.arg(today)::date
order by i.id;

-- ---------- fee structures (A-09) ----------

-- name: InsertStructure :exec
insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status,
                            row_version, created_at, updated_at,
                            penalty_amount, penalty_type, penalty_after_days, penalty_mode, penalty_cap,
                            hold_grace_days, hold_ignore_below, hold_blocks, hold_lift_roles, hold_reasons)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20);

-- name: GetStructure :one
select * from fee_structures where tenant_id = $1 and id = $2;

-- name: GetStructureForUpdate :one
select * from fee_structures where tenant_id = $1 and id = $2 for update;

-- name: ListStructures :many
select * from fee_structures
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(academic_year_id)::uuid is null or academic_year_id = sqlc.narg(academic_year_id))
  and (sqlc.narg(programme_id)::uuid is null or programme_id = sqlc.narg(programme_id))
  and (sqlc.narg(level)::int is null or level = sqlc.narg(level))
  and (sqlc.narg(category)::text is null or category = sqlc.narg(category))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
order by academic_year_id, programme_id, level, category, version desc
limit sqlc.arg(row_limit);

-- name: PublishedStructureForUpdate :one
select * from fee_structures
where tenant_id = $1 and academic_year_id = $2 and programme_id = $3 and level = $4 and category = $5
  and status = 'published'
for update;

-- name: PublishedStructure :one
select * from fee_structures
where tenant_id = $1 and academic_year_id = $2 and programme_id = $3 and level = $4 and category = $5
  and status = 'published';

-- name: NextStructureNumber :one
select (coalesce(max(version), 0) + 1)::int as next from fee_structures
where tenant_id = $1 and academic_year_id = $2 and programme_id = $3 and level = $4 and category = $5;

-- name: UpdateStructure :execrows
-- Optimistic lock: only if the row is still at the version before this change.
update fee_structures
set status = sqlc.arg(status), published_at = sqlc.narg(published_at), published_by = sqlc.narg(published_by),
    row_version = sqlc.arg(row_version), updated_at = sqlc.arg(updated_at),
    penalty_amount = sqlc.narg(penalty_amount), penalty_type = sqlc.narg(penalty_type),
    penalty_after_days = sqlc.narg(penalty_after_days), penalty_mode = sqlc.narg(penalty_mode),
    penalty_cap = sqlc.narg(penalty_cap), hold_grace_days = sqlc.arg(hold_grace_days),
    hold_ignore_below = sqlc.arg(hold_ignore_below), hold_blocks = sqlc.arg(hold_blocks),
    hold_lift_roles = sqlc.arg(hold_lift_roles), hold_reasons = sqlc.arg(hold_reasons)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and row_version = sqlc.arg(row_version)::int - 1;

-- name: DeleteDraftStructure :execrows
delete from fee_structures
where tenant_id = $1 and id = $2 and row_version = $3 and status = 'draft';

-- name: ListStructureItems :many
select structure_id, item_code, amount from fee_structure_items
where tenant_id = $1 and structure_id = any(sqlc.arg(structure_ids)::uuid[])
order by structure_id, amount desc, item_code;

-- name: ListStructureInstalments :many
select structure_id, seq, (percent * 100)::int as basis_points, due_on, blocks_registration
from fee_structure_instalments
where tenant_id = $1 and structure_id = any(sqlc.arg(structure_ids)::uuid[])
order by structure_id, seq;

-- name: InsertStructureItem :exec
insert into fee_structure_items (tenant_id, structure_id, item_code, amount) values ($1, $2, $3, $4);

-- name: InsertStructureInstalment :exec
insert into fee_structure_instalments (tenant_id, structure_id, seq, percent, due_on, blocks_registration)
values (sqlc.arg(tenant_id), sqlc.arg(structure_id), sqlc.arg(seq),
        (sqlc.arg(basis_points)::int / 100.0)::numeric(5, 2), sqlc.arg(due_on), sqlc.arg(blocks_registration));

-- name: DeleteStructureItems :exec
delete from fee_structure_items where tenant_id = $1 and structure_id = $2;

-- name: DeleteStructureInstalments :exec
delete from fee_structure_instalments where tenant_id = $1 and structure_id = $2;

-- ---------- allocation (M18) ----------

-- name: GetInvoice :one
select * from invoices where tenant_id = $1 and id = $2;

-- name: GetInvoiceForUpdate :one
select * from invoices where tenant_id = $1 and id = $2 for update;

-- name: UpdateInvoice :execrows
update invoices set status = sqlc.arg(status), version = sqlc.arg(version), total = sqlc.arg(total),
                    credited = sqlc.arg(credited), updated_at = now()
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(prev_version);

-- name: InsertAllocation :exec
insert into invoice_allocations (tenant_id, invoice_id, payment_id, seq, amount, allocated_at, source)
values ($1, $2, $3, $4, $5, $6, $7);

-- ---------- credit ----------

-- name: LockStudentCredit :exec
select pg_advisory_xact_lock(hashtextextended('student_credit:' || sqlc.arg(student_id)::uuid::text, 0));

-- name: CreditBalance :one
select coalesce(sum(amount), 0)::bigint from student_credits where tenant_id = $1 and student_id = $2;

-- name: CreditBalances :many
select student_id, sum(amount)::bigint as balance from student_credits
where tenant_id = $1 and student_id = any(sqlc.arg(student_ids)::uuid[])
group by student_id;

-- name: CreditEntries :many
select * from student_credits where tenant_id = $1 and student_id = $2 order by created_at, id;

-- name: InsertCredit :execrows
insert into student_credits (id, tenant_id, student_id, amount, kind, source_ref, invoice_id, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8)
on conflict (tenant_id, kind, source_ref) do nothing;

-- ---------- students without an invoice ----------

-- name: RecordGap :exec
insert into fee_invoice_gaps (tenant_id, student_id, academic_year_id, programme_id, level, category, reason, recorded_at)
values ($1, $2, $3, $4, $5, $6, $7, $8)
on conflict (tenant_id, student_id, academic_year_id) do update
set programme_id = excluded.programme_id, level = excluded.level, category = excluded.category,
    reason = excluded.reason, recorded_at = excluded.recorded_at;

-- name: DeleteGap :exec
delete from fee_invoice_gaps where tenant_id = $1 and student_id = $2 and academic_year_id = $3;

-- name: ListGaps :many
select * from fee_invoice_gaps where tenant_id = $1 and academic_year_id = $2 order by recorded_at, student_id;

-- ---------- waivers ----------

-- name: InsertWaiver :exec
insert into waivers (id, tenant_id, invoice_id, student_id, sponsor, reason, amount, status, requested_by, requested_at,
                     lines, percent_bp, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: GetWaiver :one
select * from waivers where tenant_id = $1 and id = $2;

-- name: GetWaiverForUpdate :one
select * from waivers where tenant_id = $1 and id = $2 for update;

-- name: UpdateWaiver :execrows
update waivers set status = sqlc.arg(status), approved_by = sqlc.narg(approved_by), decided_by = sqlc.narg(decided_by),
                   decided_at = sqlc.narg(decided_at), reject_reason = sqlc.arg(reject_reason), version = sqlc.arg(version)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(version)::int - 1;

-- name: ListWaivers :many
select * from waivers
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(invoice_id)::uuid is null or invoice_id = sqlc.narg(invoice_id))
  and (sqlc.narg(student_id)::uuid is null or student_id = sqlc.narg(student_id))
order by requested_at desc, id
limit sqlc.arg(row_limit);

-- ---------- scholarship schemes ----------

-- name: InsertScheme :exec
insert into scholarship_schemes (id, tenant_id, code, name, type, value, items, min_level, max_level, faculty_ids,
                                 programme_ids, categories, sex, min_cgpa, renewal, budget_cap, funded_by, status,
                                 created_by, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $21);

-- name: GetScheme :one
select * from scholarship_schemes where tenant_id = $1 and id = $2;

-- name: GetSchemeForUpdate :one
select * from scholarship_schemes where tenant_id = $1 and id = $2 for update;

-- name: UpdateScheme :execrows
update scholarship_schemes
set code = sqlc.arg(code), name = sqlc.arg(name), type = sqlc.arg(type), value = sqlc.arg(value), items = sqlc.arg(items),
    min_level = sqlc.narg(min_level), max_level = sqlc.narg(max_level), faculty_ids = sqlc.arg(faculty_ids),
    programme_ids = sqlc.arg(programme_ids), categories = sqlc.arg(categories), sex = sqlc.arg(sex),
    min_cgpa = sqlc.narg(min_cgpa), renewal = sqlc.arg(renewal), budget_cap = sqlc.narg(budget_cap),
    funded_by = sqlc.arg(funded_by), status = sqlc.arg(status), return_reason = sqlc.arg(return_reason),
    submitted_by = sqlc.narg(submitted_by), submitted_at = sqlc.narg(submitted_at), approved_by = sqlc.narg(approved_by),
    approved_at = sqlc.narg(approved_at), archived_at = sqlc.narg(archived_at), version = sqlc.arg(version),
    updated_at = sqlc.arg(updated_at)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(version)::int - 1;

-- name: ListSchemes :many
select * from scholarship_schemes
where tenant_id = sqlc.arg(tenant_id) and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
order by name, code;

-- ---------- nominations and awards ----------

-- name: InsertNomination :exec
insert into scholarship_nominations (id, tenant_id, scheme_id, academic_year_id, faculty_id, note, nominated_by, nominated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetNomination :one
select * from scholarship_nominations where tenant_id = $1 and id = $2;

-- name: ListNominations :many
select * from scholarship_nominations where tenant_id = $1 and id = any(sqlc.arg(ids)::uuid[]) order by nominated_at, id;

-- name: InsertAward :exec
insert into scholarship_awards (id, tenant_id, scheme_id, nomination_id, academic_year_id, student_id, amount, over_budget,
                                status, nominated_by, version, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: GetAward :one
select * from scholarship_awards where tenant_id = $1 and id = $2;

-- name: GetAwardForUpdate :one
select * from scholarship_awards where tenant_id = $1 and id = $2 for update;

-- name: UpdateAward :execrows
update scholarship_awards
set amount = sqlc.arg(amount), status = sqlc.arg(status), decided_by = sqlc.narg(decided_by), decided_at = sqlc.narg(decided_at),
    reject_reason = sqlc.arg(reject_reason), revoke_requested_by = sqlc.narg(revoke_requested_by),
    revoke_requested_at = sqlc.narg(revoke_requested_at), revoke_reason = sqlc.arg(revoke_reason),
    revoked_by = sqlc.narg(revoked_by), revoked_at = sqlc.narg(revoked_at), invoice_id = sqlc.narg(invoice_id),
    version = sqlc.arg(version)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(version)::int - 1;

-- name: ListAwards :many
select * from scholarship_awards
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(scheme_id)::uuid is null or scheme_id = sqlc.narg(scheme_id))
  and (sqlc.narg(nomination_id)::uuid is null or nomination_id = sqlc.narg(nomination_id))
  and (sqlc.narg(academic_year_id)::uuid is null or academic_year_id = sqlc.narg(academic_year_id))
  and (sqlc.narg(student_id)::uuid is null or student_id = sqlc.narg(student_id))
  and (cardinality(sqlc.arg(statuses)::text[]) = 0 or status = any(sqlc.arg(statuses)::text[]))
order by created_at, id
limit sqlc.arg(row_limit);

-- name: SchemeSpend :many
select scheme_id,
       coalesce(sum(amount) filter (where status = 'approved'), 0)::bigint as spent,
       coalesce(sum(amount) filter (where status = 'nominated'), 0)::bigint as pending,
       count(*) filter (where status = 'approved')::int as recipients,
       count(*) filter (where status = 'nominated')::int as nominated
from scholarship_awards
where tenant_id = $1 and academic_year_id = $2
group by scheme_id;
