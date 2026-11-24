-- ---------- payments ----------

-- name: InsertPayment :exec
insert into payments (id, tenant_id, student_id, invoice_id, instalment_seq, amount, channel, payer_msisdn, status,
                      provider, provider_ref, initiated_by, confirmed_at, next_check_at, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16);

-- name: GetPayment :one
select * from payments where tenant_id = $1 and id = $2;

-- name: GetPaymentForUpdate :one
select * from payments where tenant_id = $1 and id = $2 for update;

-- name: PendingForInstalment :one
select * from payments
where tenant_id = $1 and invoice_id = $2 and coalesce(instalment_seq, 0) = $3
  and status in ('initiated', 'pending') and channel <> 'bank_slip';

-- name: ListStudentPayments :many
select * from payments where tenant_id = $1 and student_id = $2 order by created_at desc, id desc limit $3;

-- name: UpdatePayment :execrows
update payments
set status = sqlc.arg(status), provider_ref = sqlc.narg(provider_ref), failure_code = sqlc.narg(failure_code),
    confirmed_at = sqlc.narg(confirmed_at), check_count = sqlc.arg(check_count), next_check_at = sqlc.narg(next_check_at),
    version = sqlc.arg(version), updated_at = sqlc.arg(updated_at)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(previous_version);

-- name: InsertCallback :exec
insert into payment_callbacks (id, tenant_id, payment_id, provider, provider_ref, state, body)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: ClaimIdempotencyKey :one
insert into idempotency_keys (tenant_id, key, user_id, request_hash, response_body)
values ($1, $2, $3, $4, $5)
on conflict (tenant_id, key) do update set key = excluded.key
returning user_id, request_hash, response_body;

-- ---------- bank slips ----------

-- name: InsertSlip :exec
insert into bank_slips (id, tenant_id, student_id, invoice_id, bank_code, branch, bank_reference, amount, confirmed_amount,
                        paid_on, file_key, status, submitted_by, confirmed_by, confirmed_at, statement_line_ref, version,
                        created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18);

-- name: GetSlip :one
select * from bank_slips where tenant_id = $1 and id = $2;

-- name: GetSlipForUpdate :one
select * from bank_slips where tenant_id = $1 and id = $2 for update;

-- name: GetSlipByReference :one
select * from bank_slips where tenant_id = $1 and bank_code = $2 and bank_reference = $3 for update;

-- name: ListSlips :many
select * from bank_slips
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(student_id)::uuid is null or student_id = sqlc.narg(student_id))
order by created_at, id
limit sqlc.arg(row_limit);

-- name: PageSlips :many
-- One page of a staff queue (A-10): the statuses, a bank, a search on the slip's or the
-- statement's reference or the student (a matricule found by the caller). Oldest first, or the
-- latest change first.
select * from bank_slips
where tenant_id = sqlc.arg(tenant_id)
  and status = any(sqlc.arg(statuses)::text[])
  and (sqlc.narg(bank_code)::text is null or bank_code = sqlc.narg(bank_code)::text)
  and (sqlc.narg(search)::text is null or bank_reference ilike '%' || sqlc.narg(search)::text || '%'
       or statement_line_ref ilike '%' || sqlc.narg(search)::text || '%' or student_id = sqlc.narg(student_id)::uuid)
order by case when sqlc.arg(newest)::bool then updated_at end desc, created_at, id
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: CountSlips :one
select count(*)::int from bank_slips
where tenant_id = sqlc.arg(tenant_id)
  and status = any(sqlc.arg(statuses)::text[])
  and (sqlc.narg(bank_code)::text is null or bank_code = sqlc.narg(bank_code)::text)
  and (sqlc.narg(search)::text is null or bank_reference ilike '%' || sqlc.narg(search)::text || '%'
       or statement_line_ref ilike '%' || sqlc.narg(search)::text || '%' or student_id = sqlc.narg(student_id)::uuid);

-- name: SlipFacets :many
-- How many slips of the statuses each bank and status has (the queue's filter menu).
select bank_code, status, count(*)::int as n from bank_slips
where tenant_id = sqlc.arg(tenant_id) and status = any(sqlc.arg(statuses)::text[])
group by bank_code, status
order by bank_code, status;

-- name: UpdateSlip :execrows
update bank_slips
set branch = sqlc.arg(branch), bank_code = sqlc.arg(bank_code), bank_reference = sqlc.arg(bank_reference),
    amount = sqlc.arg(amount), confirmed_amount = sqlc.narg(confirmed_amount), paid_on = sqlc.arg(paid_on),
    file_key = sqlc.narg(file_key), status = sqlc.arg(status), confirmed_by = sqlc.narg(confirmed_by),
    confirmed_at = sqlc.narg(confirmed_at), statement_line_ref = sqlc.narg(statement_line_ref),
    approved_by = sqlc.narg(approved_by), approved_at = sqlc.narg(approved_at), reject_reason = sqlc.narg(reject_reason),
    payment_id = sqlc.narg(payment_id), version = sqlc.arg(version), updated_at = sqlc.arg(updated_at)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(previous_version);

-- ---------- statement lines ----------

-- name: InsertLine :execrows
insert into bank_statement_lines (id, tenant_id, bank_code, reference, amount, paid_on, status, note, imported_by, imported_at)
values ($1, $2, $3, $4, $5, $6, 'unmatched', '', $7, $8)
on conflict (tenant_id, bank_code, reference) do nothing;

-- name: GetLine :one
select * from bank_statement_lines where tenant_id = $1 and id = $2;

-- name: GetLineForUpdate :one
select * from bank_statement_lines where tenant_id = $1 and id = $2 for update;

-- name: GetLineByReference :one
select * from bank_statement_lines where tenant_id = $1 and bank_code = $2 and reference = $3 for update;

-- name: ListLines :many
select * from bank_statement_lines
where tenant_id = sqlc.arg(tenant_id) and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
order by paid_on, id
limit sqlc.arg(row_limit);

-- name: PageLines :many
-- One page of the statement queue: a status, a bank, a search on the reference.
select * from bank_statement_lines
where tenant_id = sqlc.arg(tenant_id) and status = sqlc.arg(status)
  and (sqlc.narg(bank_code)::text is null or bank_code = sqlc.narg(bank_code)::text)
  and (sqlc.narg(search)::text is null or reference ilike '%' || sqlc.narg(search)::text || '%')
order by paid_on, id
limit sqlc.arg(row_limit) offset sqlc.arg(row_offset);

-- name: CountLines :one
select count(*)::int from bank_statement_lines
where tenant_id = sqlc.arg(tenant_id) and status = sqlc.arg(status)
  and (sqlc.narg(bank_code)::text is null or bank_code = sqlc.narg(bank_code)::text)
  and (sqlc.narg(search)::text is null or reference ilike '%' || sqlc.narg(search)::text || '%');

-- name: LineBanks :many
select bank_code, count(*)::int as n from bank_statement_lines
where tenant_id = sqlc.arg(tenant_id) and status = sqlc.arg(status)
group by bank_code
order by bank_code;

-- name: UpdateLine :execrows
update bank_statement_lines
set status = sqlc.arg(status), slip_id = sqlc.narg(slip_id), note = sqlc.arg(note), resolved_by = sqlc.narg(resolved_by),
    resolved_at = sqlc.narg(resolved_at), version = sqlc.arg(version)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(previous_version);

-- ---------- receipts ----------

-- name: NextReceiptValue :one
insert into receipt_counters (tenant_id, year, next_value) values ($1, $2, 2)
on conflict (tenant_id, year) do update set next_value = receipt_counters.next_value + 1
returning (next_value - 1)::bigint as value;

-- name: InsertReceipt :execrows
insert into receipts (id, tenant_id, payment_id, number, verification_code, student_id, holder_name, matricule, amount,
                      channel, allocations, balance_after, issued_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
on conflict (tenant_id, payment_id) do nothing;

-- name: GetReceiptByPayment :one
select * from receipts where tenant_id = $1 and payment_id = $2;

-- name: GetReceipt :one
select * from receipts where tenant_id = $1 and id = $2;

-- name: GetReceiptByCode :one
select * from receipts where tenant_id = $1 and verification_code = $2;

-- name: ListStudentReceipts :many
select * from receipts where tenant_id = $1 and student_id = $2 order by issued_at desc, id desc limit $3;

-- ---------- reconciliation ----------

-- name: ReconciliationCounts :one
select
  (select count(*) from bank_statement_lines l where l.tenant_id = sqlc.arg(tenant_id) and l.status = 'unmatched')::int as unmatched_lines,
  (select coalesce(min(l.paid_on), '0001-01-01'::date) from bank_statement_lines l where l.tenant_id = sqlc.arg(tenant_id) and l.status = 'unmatched')::date as oldest_unmatched,
  (select count(*) from bank_slips s where s.tenant_id = sqlc.arg(tenant_id) and s.status = 'pending')::int as slips_to_check,
  (select count(*) from bank_slips s where s.tenant_id = sqlc.arg(tenant_id) and s.status = 'confirmed_by_cashier')::int as slips_to_approve,
  (select coalesce(min(s.created_at), '0001-01-01 00:00:00Z'::timestamptz) from bank_slips s where s.tenant_id = sqlc.arg(tenant_id) and s.status in ('pending', 'confirmed_by_cashier'))::timestamptz as oldest_slip,
  (select count(*) from payments p where p.tenant_id = sqlc.arg(tenant_id) and p.status in ('initiated', 'pending'))::int as payments_pending,
  (select coalesce(min(p.created_at), '0001-01-01 00:00:00Z'::timestamptz) from payments p where p.tenant_id = sqlc.arg(tenant_id) and p.status in ('initiated', 'pending'))::timestamptz as oldest_pending,
  (select count(*) from payments p where p.tenant_id = sqlc.arg(tenant_id) and p.status = 'confirmed' and p.confirmed_at >= sqlc.arg(day_start)::timestamptz and p.confirmed_at < sqlc.arg(day_end)::timestamptz)::int as confirmed_today,
  (select coalesce(sum(p.amount), 0) from payments p where p.tenant_id = sqlc.arg(tenant_id) and p.status = 'confirmed' and p.confirmed_at >= sqlc.arg(day_start)::timestamptz and p.confirmed_at < sqlc.arg(day_end)::timestamptz)::bigint as confirmed_today_amount;
