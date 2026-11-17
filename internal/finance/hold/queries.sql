-- name: ListActiveHolds :many
select id, student_id, kind, source_type, source_ref, status, placed_at, lifted_at
from holds
where tenant_id = $1 and student_id = $2 and status = 'active'
order by placed_at;
