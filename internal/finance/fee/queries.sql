-- name: GetInvoiceForYear :one
select id, student_id, academic_year_id, structure_id, status, total, version
from invoices
where tenant_id = $1 and student_id = $2 and academic_year_id = $3 and kind = 'tuition';

-- name: ListInvoiceLines :many
select item_code, amount from invoice_lines
where tenant_id = $1 and invoice_id = $2
order by amount desc, item_code;

-- name: ListInvoiceInstalments :many
select seq, amount, due_on, blocks_registration from invoice_instalments
where tenant_id = $1 and invoice_id = $2
order by seq;

-- name: ListInvoiceAllocations :many
select payment_id, seq, amount, allocated_at from invoice_allocations
where tenant_id = $1 and invoice_id = $2
order by allocated_at, seq;

-- name: ListApprovedWaivers :many
select id, sponsor, amount from waivers
where tenant_id = $1 and invoice_id = $2 and status = 'approved'
order by id;
