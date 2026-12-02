-- +goose Up
-- M26 Facilities & venues, first slice (Admin Flows A-37, L-04, State Machines 8.3 and 8.4,
-- Paper "University System · Admin" Phase 7). The Facilities office keeps the venue register;
-- staff book a venue for a session outside the timetable, straight away or after the office
-- approves when the venue needs it (approving refuses the requests it overlaps); staff report a
-- problem in a venue and the office assigns it to a technician. A booking's "used" and a done
-- ticket's "closed" after 7 days are read from the dates, not stored.

create table venues (
  id                 uuid not null,
  tenant_id          uuid not null,
  code               text not null,           -- LAB-CS-1, AMPHI-250
  name_en            text not null,
  name_fr            text not null,
  kind               text not null check (kind in ('lecture_hall', 'classroom', 'lab', 'hall', 'meeting_room', 'sports')),
  campus_id          uuid not null,
  building           text not null default '', -- building and floor, as people say it
  seats              int  not null check (seats between 1 and 5000),
  equipment          text[] not null default '{}',
  needs_approval     boolean not null default false,
  owner_unit_id      uuid,                     -- a faculty or department that owns it, if any
  owner_books_freely boolean not null default false,
  status             text not null check (status in ('in_use', 'out_of_service', 'archived')),
  out_reason         text not null default '',
  out_ticket_id      uuid,                     -- the ticket that took it out of service
  version            int  not null default 1,
  created_at         timestamptz not null,
  updated_at         timestamptz not null,
  primary key (tenant_id, id),
  unique (tenant_id, code),
  check (owner_books_freely = false or owner_unit_id is not null)
);
create index venues_status on venues (tenant_id, status, code);
select enable_tenant_rls('venues');

create table venue_bookings (
  id          uuid not null,
  tenant_id   uuid not null,
  venue_id    uuid not null,
  reference   text not null,                   -- BK-2026-000123
  starts_at   timestamptz not null,
  ends_at     timestamptz not null,
  purpose     text not null,
  people      int  not null check (people >= 1),
  status      text not null check (status in ('requested', 'booked', 'refused', 'cancelled')),
  booked_by   uuid not null,
  booked_at   timestamptz not null,
  decided_by  uuid,
  decided_at  timestamptz,
  reason      text not null default '',        -- why refused or cancelled; the approver's note
  version     int  not null default 1,
  primary key (tenant_id, id),
  unique (tenant_id, reference),
  check (ends_at > starts_at),
  foreign key (tenant_id, venue_id) references venues (tenant_id, id)
);
create index venue_bookings_venue on venue_bookings (tenant_id, venue_id, starts_at);
create index venue_bookings_status on venue_bookings (tenant_id, status, starts_at);
create index venue_bookings_booker on venue_bookings (tenant_id, booked_by, starts_at);
select enable_tenant_rls('venue_bookings');

create table facility_counters (               -- reference numbers per prefix and year
  tenant_id  uuid not null,
  prefix     text not null,
  year       int  not null,
  next_value int  not null,
  primary key (tenant_id, prefix, year)
);
select enable_tenant_rls('facility_counters');

create table technicians (                     -- who fixes things: not always staff with an account
  id         uuid not null,
  tenant_id  uuid not null,
  name       text not null,
  trade      text not null default '',         -- electrician, carpenter, AV technician
  active     boolean not null default true,
  created_at timestamptz not null,
  primary key (tenant_id, id)
);
select enable_tenant_rls('technicians');

create table maintenance_tickets (
  id            uuid not null,
  tenant_id     uuid not null,
  reference     text not null,                 -- MNT-2026-000151
  venue_id      uuid,                          -- the venue, when it is one of the register's
  location      text not null default '',      -- otherwise where: Hall B · Room C-214
  problem       text not null,
  detail        text not null default '',
  priority      text not null check (priority in ('normal', 'urgent')),
  status        text not null check (status in ('reported', 'assigned', 'in_progress', 'done', 'closed')),
  reported_by   uuid not null,
  reported_at   timestamptz not null,
  technician_id uuid,
  assigned_at   timestamptz,
  done_at       timestamptz,
  closed_at     timestamptz,
  note          text not null default '',      -- the office's note to the technician
  reopened      int  not null default 0,       -- times the reporter said it isn't fixed
  version       int  not null default 1,
  primary key (tenant_id, id),
  unique (tenant_id, reference),
  check (venue_id is not null or location <> ''),
  check ((status in ('reported')) or technician_id is not null),
  foreign key (tenant_id, venue_id) references venues (tenant_id, id),
  foreign key (tenant_id, technician_id) references technicians (tenant_id, id)
);
create index maintenance_tickets_status on maintenance_tickets (tenant_id, status, reported_at);
create index maintenance_tickets_venue on maintenance_tickets (tenant_id, venue_id);
create index maintenance_tickets_reporter on maintenance_tickets (tenant_id, reported_by, reported_at);
select enable_tenant_rls('maintenance_tickets');

-- +goose Down
drop table maintenance_tickets, technicians, facility_counters, venue_bookings, venues;
