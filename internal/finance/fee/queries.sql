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

-- ---------- fee structures (A-09) ----------

-- name: InsertStructure :exec
insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status,
                            row_version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10);

-- name: GetStructure :one
select id, academic_year_id, programme_id, level, category, version, status, published_at, published_by,
       row_version, created_at, updated_at
from fee_structures where tenant_id = $1 and id = $2;

-- name: GetStructureForUpdate :one
select id, academic_year_id, programme_id, level, category, version, status, published_at, published_by,
       row_version, created_at, updated_at
from fee_structures where tenant_id = $1 and id = $2 for update;

-- name: ListStructures :many
select id, academic_year_id, programme_id, level, category, version, status, published_at, published_by,
       row_version, created_at, updated_at
from fee_structures
where tenant_id = sqlc.arg(tenant_id)
  and (sqlc.narg(academic_year_id)::uuid is null or academic_year_id = sqlc.narg(academic_year_id))
  and (sqlc.narg(programme_id)::uuid is null or programme_id = sqlc.narg(programme_id))
  and (sqlc.narg(level)::int is null or level = sqlc.narg(level))
  and (sqlc.narg(category)::text is null or category = sqlc.narg(category))
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
order by academic_year_id, programme_id, level, category, version desc
limit sqlc.arg(row_limit);

-- name: PublishedStructureForUpdate :one
select id, academic_year_id, programme_id, level, category, version, status, published_at, published_by,
       row_version, created_at, updated_at
from fee_structures
where tenant_id = $1 and academic_year_id = $2 and programme_id = $3 and level = $4 and category = $5
  and status = 'published'
for update;

-- name: NextStructureNumber :one
select (coalesce(max(version), 0) + 1)::int as next from fee_structures
where tenant_id = $1 and academic_year_id = $2 and programme_id = $3 and level = $4 and category = $5;

-- name: UpdateStructure :execrows
-- Optimistic lock: only if the row is still at the version before this change.
update fee_structures
set status = sqlc.arg(status), published_at = sqlc.narg(published_at), published_by = sqlc.narg(published_by),
    row_version = sqlc.arg(row_version), updated_at = sqlc.arg(updated_at)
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

-- name: GetInvoiceForUpdate :one
select id, student_id, academic_year_id, structure_id, status, total, version
from invoices where tenant_id = $1 and id = $2 for update;

-- name: UpdateInvoiceStatus :execrows
update invoices set status = sqlc.arg(status), version = sqlc.arg(version)
where tenant_id = sqlc.arg(tenant_id) and id = sqlc.arg(id) and version = sqlc.arg(version)::int - 1;

-- name: InsertAllocation :exec
insert into invoice_allocations (tenant_id, invoice_id, payment_id, seq, amount, allocated_at)
values ($1, $2, $3, $4, $5, $6);
