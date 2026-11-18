-- name: GetProgress :one
-- The wizard's progress, with the names of who is editing and who saved last. No row yet: not started.
select s.reached, s.first_year, s.editor_id, s.editor_until, s.finished_at, s.version, s.updated_at, s.updated_by,
       coalesce(ep.given_names || ' ' || ep.family_name, '')::text as editor_name,
       coalesce(up.given_names || ' ' || up.family_name, '')::text as updated_by_name
from setup_progress s
left join users eu on eu.tenant_id = s.tenant_id and eu.id = s.editor_id
left join persons ep on ep.tenant_id = eu.tenant_id and ep.id = eu.person_id
left join users uu on uu.tenant_id = s.tenant_id and uu.id = s.updated_by
left join persons up on up.tenant_id = uu.tenant_id and up.id = uu.person_id
where s.tenant_id = sqlc.arg(tenant_id);

-- name: LockProgress :exec
select 1 from setup_progress where tenant_id = sqlc.arg(tenant_id) for update;

-- name: SaveProgress :execrows
-- Insert on the first save (old_version 0), otherwise only if nobody saved in between.
insert into setup_progress (tenant_id, reached, first_year, editor_id, editor_until, finished_at, version, updated_at, updated_by)
values (sqlc.arg(tenant_id), sqlc.arg(reached), sqlc.arg(first_year), sqlc.narg(editor_id), sqlc.narg(editor_until),
        sqlc.narg(finished_at), sqlc.arg(new_version), sqlc.arg(updated_at), sqlc.narg(updated_by))
on conflict (tenant_id) do update
set reached = excluded.reached, first_year = excluded.first_year, editor_id = excluded.editor_id,
    editor_until = excluded.editor_until, finished_at = excluded.finished_at, version = excluded.version,
    updated_at = excluded.updated_at, updated_by = excluded.updated_by
where setup_progress.tenant_id = sqlc.arg(tenant_id) and setup_progress.version = sqlc.arg(old_version);
