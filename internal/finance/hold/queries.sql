-- name: ListActiveHolds :many
select id, student_id, kind, source_type, source_ref, status, placed_at, lifted_at
from holds
where tenant_id = $1 and student_id = $2 and status = 'active'
order by placed_at;

-- name: LiftHold :execrows
update holds set status = 'lifted', lifted_at = $3
where tenant_id = $1 and id = $2 and status = 'active';

-- name: ListActiveFromSource :many
select id, student_id, kind, source_type, source_ref, status, placed_at, lifted_at
from holds
where tenant_id = $1 and student_id = $2 and status = 'active' and source_type = 'invoice_instalment'
  and source_ref like sqlc.arg(source_prefix)::text || ':%'
for update;
