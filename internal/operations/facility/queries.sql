-- ---------- venues ----------

-- name: InsertVenue :exec
insert into venues (id, tenant_id, code, name_en, name_fr, kind, campus_id, building, seats, equipment, needs_approval,
  owner_unit_id, owner_books_freely, status, out_reason, out_ticket_id, version, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: GetVenue :one
select * from venues where tenant_id = $1 and id = $2;

-- name: GetVenueForUpdate :one
select * from venues where tenant_id = $1 and id = $2 for update;

-- name: ListVenues :many
-- status null: every venue but the archived ones.
select * from venues
where tenant_id = $1
  and ((sqlc.narg(status)::text is null and status <> 'archived') or status = sqlc.narg(status))
  and (sqlc.narg(campus_id)::uuid is null or campus_id = sqlc.narg(campus_id))
order by code;

-- name: UpdateVenue :execrows
update venues set name_en = $3, name_fr = $4, kind = $5, campus_id = $6, building = $7, seats = $8, equipment = $9,
  needs_approval = $10, owner_unit_id = $11, owner_books_freely = $12, status = $13, out_reason = $14, out_ticket_id = $15,
  updated_at = $16, version = version + 1
where tenant_id = $1 and id = $2 and version = $17;

-- ---------- bookings ----------

-- name: InsertBooking :exec
insert into venue_bookings (id, tenant_id, venue_id, reference, starts_at, ends_at, purpose, people, status, booked_by, booked_at,
  decided_by, decided_at, reason, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15);

-- name: GetBooking :one
select * from venue_bookings where tenant_id = $1 and id = $2;

-- name: GetBookingForUpdate :one
select * from venue_bookings where tenant_id = $1 and id = $2 for update;

-- name: ListBookings :many
select * from venue_bookings
where tenant_id = $1
  and (cardinality(sqlc.arg(statuses)::text[]) = 0 or status = any(sqlc.arg(statuses)::text[]))
  and (sqlc.narg(venue_id)::uuid is null or venue_id = sqlc.narg(venue_id))
  and (sqlc.narg(booked_by)::uuid is null or booked_by = sqlc.narg(booked_by))
  and (sqlc.narg(from_at)::timestamptz is null or ends_at > sqlc.narg(from_at))
  and (sqlc.narg(to_at)::timestamptz is null or starts_at < sqlc.narg(to_at))
order by starts_at, booked_at
limit $2;

-- name: LockVenueBookings :exec
-- Bookings of one venue are decided one at a time: the venue row is the lock.
select 1 from venues where tenant_id = $1 and id = $2 for update;

-- name: UpdateBooking :execrows
update venue_bookings set status = $3, decided_by = $4, decided_at = $5, reason = $6, version = version + 1
where tenant_id = $1 and id = $2 and version = $7;

-- ---------- technicians ----------

-- name: InsertTechnician :exec
insert into technicians (id, tenant_id, name, trade, active, created_at) values ($1, $2, $3, $4, $5, $6);

-- name: ListTechnicians :many
select * from technicians where tenant_id = $1 and (not sqlc.arg(active_only)::boolean or active) order by name;

-- name: GetTechnician :one
select * from technicians where tenant_id = $1 and id = $2;

-- name: SetTechnicianActive :execrows
update technicians set active = $3 where tenant_id = $1 and id = $2;

-- ---------- tickets ----------

-- name: InsertTicket :exec
insert into maintenance_tickets (id, tenant_id, reference, venue_id, location, problem, detail, priority, status, reported_by,
  reported_at, technician_id, assigned_at, done_at, closed_at, note, reopened, version)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18);

-- name: GetTicket :one
select * from maintenance_tickets where tenant_id = $1 and id = $2;

-- name: GetTicketForUpdate :one
select * from maintenance_tickets where tenant_id = $1 and id = $2 for update;

-- name: ListTickets :many
select * from maintenance_tickets
where tenant_id = $1
  and (cardinality(sqlc.arg(statuses)::text[]) = 0 or status = any(sqlc.arg(statuses)::text[]))
  and (sqlc.narg(reported_by)::uuid is null or reported_by = sqlc.narg(reported_by))
  and (sqlc.narg(venue_id)::uuid is null or venue_id = sqlc.narg(venue_id))
order by reported_at desc
limit $2;

-- name: UpdateTicket :execrows
update maintenance_tickets set priority = $3, status = $4, technician_id = $5, assigned_at = $6, done_at = $7, closed_at = $8,
  note = $9, reopened = $10, version = version + 1
where tenant_id = $1 and id = $2 and version = $11;

-- name: NextFacilityNumber :one
insert into facility_counters (tenant_id, prefix, year, next_value) values ($1, $2, $3, 2)
on conflict (tenant_id, prefix, year) do update set next_value = facility_counters.next_value + 1
returning next_value - 1;
