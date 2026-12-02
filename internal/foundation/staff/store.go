package staff

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/staff/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, m Member) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	if err := q.InsertPerson(ctx, db.InsertPersonParams{ID: m.PersonID, TenantID: tid, FamilyName: m.FamilyName,
		GivenNames: m.GivenNames, CreatedAt: m.CreatedAt}); err != nil {
		return err
	}
	if err := q.InsertUser(ctx, db.InsertUserParams{ID: m.UserID, TenantID: tid, PersonID: m.PersonID, OidcSubject: m.Subject,
		Locale: strp(m.Locale), Status: string(m.Status), Version: int32(m.Version), InvitedAt: m.InvitedAt,
		InviteExpiresAt: m.InviteExpiresAt, CreatedAt: m.CreatedAt}); err != nil {
		return err
	}
	err = q.InsertStaffMember(ctx, db.InsertStaffMemberParams{TenantID: tid, PersonID: m.PersonID, StaffNumber: m.StaffNumber,
		Contract: string(m.Contract), Email: m.Email, Phone: m.Phone, CreatedAt: m.CreatedAt})
	if database.IsUniqueViolation(err) { // checked before, so another request won the race
		return ErrStaffNumberTaken
	}
	return err
}

func (PGStore) Get(ctx context.Context, userID uuid.UUID) (Member, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Member{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetMember(ctx, db.GetMemberParams{TenantID: tid, ID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, ErrNotFound
	}
	if err != nil {
		return Member{}, err
	}
	return fromRow(db.ListMembersRow(r)), nil
}

func (s PGStore) GetForUpdate(ctx context.Context, userID uuid.UUID) (Member, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Member{}, err
	}
	if err := db.New(database.Conn(ctx)).LockUser(ctx, db.LockUserParams{TenantID: tid, ID: userID}); err != nil &&
		!errors.Is(err, pgx.ErrNoRows) {
		return Member{}, err
	}
	return s.Get(ctx, userID)
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Member, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListMembersParams{TenantID: tid, RowLimit: int32(limit)}
	if f.Status != "" {
		s := string(f.Status)
		p.Status = &s
	}
	if f.Contract != "" {
		c := string(f.Contract)
		p.Contract = &c
	}
	if f.Query != "" {
		q := escapeLike(f.Query)
		p.Q = &q
	}
	if f.After != nil {
		p.AfterID, p.AfterFamily, p.AfterGiven = &f.After.UserID, &f.After.FamilyName, &f.After.GivenNames
	}
	rows, err := db.New(database.Conn(ctx)).ListMembers(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, m Member) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	n, err := q.UpdateUser(ctx, db.UpdateUserParams{TenantID: tid, ID: m.UserID, Locale: strp(m.Locale), Status: string(m.Status),
		InviteExpiresAt: m.InviteExpiresAt, ActivatedAt: m.ActivatedAt, DeactivatedAt: m.DeactivatedAt, Version: int32(m.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	if err := q.UpdatePerson(ctx, db.UpdatePersonParams{TenantID: tid, ID: m.PersonID, GivenNames: m.GivenNames,
		FamilyName: m.FamilyName}); err != nil {
		return err
	}
	err = q.UpdateStaffMember(ctx, db.UpdateStaffMemberParams{TenantID: tid, PersonID: m.PersonID, StaffNumber: m.StaffNumber,
		Contract: string(m.Contract), Email: m.Email, Phone: m.Phone})
	if database.IsUniqueViolation(err) {
		return ErrStaffNumberTaken
	}
	return err
}

func (PGStore) StaffNumberTaken(ctx context.Context, number string, except uuid.UUID) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).StaffNumberTaken(ctx, db.StaffNumberTakenParams{TenantID: tid, StaffNumber: number, PersonID: except})
}

func (PGStore) EmailTaken(ctx context.Context, email string, except uuid.UUID) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).EmailTaken(ctx, db.EmailTakenParams{TenantID: tid, Email: email, PersonID: except})
}

func fromRow(r db.ListMembersRow) Member {
	m := Member{UserID: r.UserID, PersonID: r.PersonID, Subject: r.OidcSubject, GivenNames: r.GivenNames,
		FamilyName: r.FamilyName, StaffNumber: r.StaffNumber, Contract: Contract(r.Contract), Email: r.Email, Phone: r.Phone,
		Status: Status(r.Status), InvitedAt: r.InvitedAt, InviteExpiresAt: r.InviteExpiresAt, ActivatedAt: r.ActivatedAt, LastSignInAt: r.LastSignInAt,
		DeactivatedAt: r.DeactivatedAt, Version: int(r.Version), CreatedAt: r.CreatedAt}
	if r.Locale != nil {
		m.Locale = *r.Locale
	}
	return m
}

func strp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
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

func (PGStore) Names(ctx context.Context, people []uuid.UUID) (map[uuid.UUID]string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).StaffNames(ctx, db.StaffNamesParams{TenantID: tid, People: people})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.GivenNames + " " + r.FamilyName
	}
	return out, nil
}
