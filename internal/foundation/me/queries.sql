-- name: GetAccount :one
-- The caller's account and person.
select u.id, u.person_id, u.locale, u.status, p.given_names, p.family_name
from users u join persons p on p.tenant_id = u.tenant_id and p.id = u.person_id
where u.tenant_id = sqlc.arg(tenant_id) and u.id = sqlc.arg(user_id);
