-- name: GetYearOn :one
select id, code, starts_on, ends_on
from academic_years
where tenant_id = sqlc.arg(tenant_id) and sqlc.arg(on_date)::date between starts_on and ends_on
order by starts_on desc
limit 1;
