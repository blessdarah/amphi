package roles

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/database"
	"unisys/internal/foundation/roles/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, a Assignment) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertAssignment(ctx, db.InsertAssignmentParams{
		ID: a.ID, TenantID: tid, UserID: a.UserID, Role: a.Role, ScopeType: string(a.Scope), ScopeID: a.ScopeID,
		ValidFrom: a.ValidFrom, ValidTo: a.ValidTo, GrantedBy: a.GrantedBy, Acting: a.Acting, Reason: strp(a.Reason),
		Version: int32(a.Version), CreatedAt: a.CreatedAt,
	})
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Assignment, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Assignment{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetAssignment(ctx, db.GetAssignmentParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Assignment, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Assignment{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetAssignmentForUpdate(ctx, db.GetAssignmentForUpdateParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) List(ctx context.Context, f Filter, at time.Time, limit int) ([]Assignment, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListAssignmentsParams{TenantID: tid, UserID: f.UserID, ScopeID: f.ScopeID, Before: f.Before, At: at, RowLimit: int32(limit)}
	if f.Role != "" {
		p.Role = &f.Role
	}
	if f.State != "" {
		s := f.State
		p.State = &s
	}
	rows, err := db.New(database.Conn(ctx)).ListAssignments(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Assignment, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, a Assignment) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateAssignment(ctx, db.UpdateAssignmentParams{
		TenantID: tid, ID: a.ID, ValidTo: a.ValidTo, Reason: strp(a.Reason), RevokedAt: a.RevokedAt,
		RevokedBy: a.RevokedBy, RevokeReason: strp(a.RevokeReason), Version: int32(a.Version),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) CountOtherCurrentHolders(ctx context.Context, role string, except uuid.UUID, at time.Time) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountCurrentHolders(ctx, db.CountCurrentHoldersParams{TenantID: tid, Role: role, ID: except, At: at})
	return int(n), err
}

func (PGStore) Overlaps(ctx context.Context, a Assignment) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).OverlappingAssignment(ctx, db.OverlappingAssignmentParams{
		TenantID: tid, UserID: a.UserID, Role: a.Role, ScopeType: string(a.Scope), ScopeID: a.ScopeID,
		ValidFrom: &a.ValidFrom, ValidTo: a.ValidTo,
	})
}

func (PGStore) User(ctx context.Context, id uuid.UUID) (Person, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Person{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetUser(ctx, db.GetUserParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrUnknownUser
	}
	if err != nil {
		return Person{}, err
	}
	return Person{UserID: r.ID, PersonID: r.PersonID, GivenNames: r.GivenNames, FamilyName: r.FamilyName, Active: appointable(r.Status)}, nil
}

func (PGStore) Users(ctx context.Context, query string, after *uuid.UUID, limit int) ([]Person, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListUsersParams{TenantID: tid, After: after, RowLimit: int32(limit)}
	if query != "" {
		q := escapeLike(query)
		p.Q = &q
	}
	rows, err := db.New(database.Conn(ctx)).ListUsers(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Person, 0, len(rows))
	for _, r := range rows {
		out = append(out, Person{UserID: r.ID, PersonID: r.PersonID, GivenNames: r.GivenNames, FamilyName: r.FamilyName, Active: appointable(r.Status)})
	}
	return out, nil
}

func one(r db.RoleAssignment, err error) (Assignment, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Assignment{}, ErrNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	return fromRow(r), nil
}

func fromRow(r db.RoleAssignment) Assignment {
	return Assignment{
		ID: r.ID, UserID: r.UserID, Role: r.Role, Scope: Scope(r.ScopeType), ScopeID: r.ScopeID,
		ValidFrom: r.ValidFrom, ValidTo: r.ValidTo, Acting: r.Acting, Reason: deref(r.Reason), GrantedBy: r.GrantedBy,
		RevokedAt: r.RevokedAt, RevokedBy: r.RevokedBy, RevokeReason: deref(r.RevokeReason),
		Version: int(r.Version), CreatedAt: r.CreatedAt,
	}
}

func strp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// escapeLike makes % and _ in a search term match themselves.
func escapeLike(s string) string {
	r := []rune{}
	for _, c := range s {
		if c == '%' || c == '_' || c == '\\' {
			r = append(r, '\\')
		}
		r = append(r, c)
	}
	return string(r)
}

// appointable: invited people can be given roles before they first sign in (A-04: initial
// roles are chosen when inviting); suspended and deactivated accounts can't.
func appointable(status string) bool { return status == "active" || status == "invited" }

func (PGStore) Holders(ctx context.Context, f Filter, at time.Time, limit int) ([]Holder, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListHoldersParams{TenantID: tid, UserID: f.UserID, ScopeID: f.ScopeID, Roles: f.Roles, At: at, RowLimit: int32(limit)}
	if f.Role != "" {
		p.Role = &f.Role
	}
	if f.State != "" {
		st := f.State
		p.State = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListHolders(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Holder, 0, len(rows))
	for _, r := range rows {
		out = append(out, Holder{Assignment: fromRow(r.RoleAssignment), GivenNames: r.GivenNames, FamilyName: r.FamilyName,
			UnitCode: r.UnitCode, UnitType: r.UnitType, UnitNameEN: r.UnitNameEn, UnitNameFR: r.UnitNameFr,
			GrantedByName: r.GrantedByName, RevokedByName: r.RevokedByName})
	}
	return out, nil
}

func (PGStore) Summary(ctx context.Context, at time.Time) (map[string]int, map[string]Change, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, nil, err
	}
	q := db.New(database.Conn(ctx))
	counts, err := q.RoleHolderCounts(ctx, db.RoleHolderCountsParams{TenantID: tid, At: at})
	if err != nil {
		return nil, nil, err
	}
	changes, err := q.RoleLastChanges(ctx, tid)
	if err != nil {
		return nil, nil, err
	}
	holders, last := map[string]int{}, map[string]Change{}
	for _, c := range counts {
		holders[c.Role] = int(c.Holders)
	}
	for _, c := range changes {
		last[c.Role] = Change{At: c.ChangedAt, By: c.ByName}
	}
	return holders, last, nil
}

// ---------- head appointments ----------

func (PGStore) InsertAppointment(ctx context.Context, a Appointment) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertAppointment(ctx, db.InsertAppointmentParams{
		ID: a.ID, TenantID: tid, UnitID: a.UnitID, Role: a.Role, UserID: a.UserID, ValidFrom: a.ValidFrom,
		ValidTo: a.ValidTo, Reason: a.Reason, Status: string(a.Status), ProposedBy: a.ProposedBy,
		Version: int32(a.Version), CreatedAt: a.CreatedAt,
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" { // one pending per post
		return ErrAppointmentWaiting
	}
	return err
}

func (PGStore) GetAppointmentForUpdate(ctx context.Context, id uuid.UUID) (Appointment, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Appointment{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetAppointmentForUpdate(ctx, db.GetAppointmentForUpdateParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Appointment{}, ErrAppointmentNotFound
	}
	if err != nil {
		return Appointment{}, err
	}
	return appointmentFrom(r), nil
}

func (PGStore) UpdateAppointment(ctx context.Context, a Appointment) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateAppointment(ctx, db.UpdateAppointmentParams{
		TenantID: tid, ID: a.ID, Status: string(a.Status), DecidedBy: a.DecidedBy, DecidedAt: a.DecidedAt,
		DecisionReason: a.DecisionReason, AssignmentID: a.AssignmentID, ValidFrom: a.ValidFrom,
		Version: int32(a.Version), UpdatedAt: a.UpdatedAt,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) Appointments(ctx context.Context, f AppointmentFilter, limit int) ([]Appointment, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListAppointmentsParams{TenantID: tid, UnitID: f.UnitID, RowLimit: int32(limit)}
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListAppointments(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Appointment, 0, len(rows))
	for _, r := range rows {
		a := appointmentFrom(db.HeadAppointment{ID: r.ID, TenantID: r.TenantID, UnitID: r.UnitID, Role: r.Role,
			UserID: r.UserID, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo, Reason: r.Reason, Status: r.Status,
			ProposedBy: r.ProposedBy, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, DecisionReason: r.DecisionReason,
			AssignmentID: r.AssignmentID, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt})
		a.GivenNames, a.FamilyName = r.GivenNames, r.FamilyName
		out = append(out, a)
	}
	return out, nil
}

func (PGStore) PostTaken(ctx context.Context, role string, unit uuid.UUID, from time.Time, to *time.Time) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).PostTaken(ctx, db.PostTakenParams{TenantID: tid, Role: role, ScopeID: unit,
		ValidFrom: &from, ValidTo: to})
}

func (PGStore) CurrentHeads(ctx context.Context, at time.Time) ([]Head, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CurrentHeads(ctx, db.CurrentHeadsParams{TenantID: tid, At: at})
	if err != nil {
		return nil, err
	}
	out := make([]Head, 0, len(rows))
	for _, r := range rows {
		out = append(out, Head{UnitID: r.UnitID, UserID: r.UserID, Name: strings.TrimSpace(r.GivenNames + " " + r.FamilyName),
			From: r.ValidFrom, To: r.ValidTo})
	}
	return out, nil
}

func appointmentFrom(r db.HeadAppointment) Appointment {
	return Appointment{ID: r.ID, UnitID: r.UnitID, Role: r.Role, UserID: r.UserID, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo,
		Reason: r.Reason, Status: AppointmentStatus(r.Status), ProposedBy: r.ProposedBy, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, DecisionReason: r.DecisionReason, AssignmentID: r.AssignmentID, Version: int(r.Version),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}
