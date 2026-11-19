package orgunit

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/database"
	"unisys/internal/foundation/orgunit/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, u Unit) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	err = q.InsertUnit(ctx, db.InsertUnitParams{
		ID: u.ID, TenantID: tid, Type: string(u.Type), Code: u.Code, NameEn: u.NameEN, NameFr: u.NameFR,
		ParentID: u.ParentID, Status: string(u.Status), Version: int32(u.Version), ProposedBy: u.ProposedBy,
		EstablishedOn: u.Established, Colour: colour(u.Colour), CreatedAt: u.CreatedAt,
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" { // unique code (refused proposals excepted)
		return ErrCodeTaken
	}
	if err != nil {
		return err
	}
	if err := q.InsertSelfClosure(ctx, db.InsertSelfClosureParams{TenantID: tid, AncestorID: u.ID}); err != nil {
		return err
	}
	if u.ParentID == nil {
		return nil
	}
	return q.InsertAncestorClosure(ctx, db.InsertAncestorClosureParams{TenantID: tid, UnitID: u.ID, ParentID: *u.ParentID})
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Unit, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Unit{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetUnit(ctx, db.GetUnitParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Unit, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Unit{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetUnitForUpdate(ctx, db.GetUnitForUpdateParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Unit, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListUnitsParams{
		TenantID: tid,
		Types:    types(f.Types),
		ParentID: f.ParentID,
		After:    f.After,
		RowLimit: int32(limit),
	}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	if f.Query != "" {
		q := escapeLike(f.Query)
		p.Q = &q
	}
	rows, err := db.New(database.Conn(ctx)).ListUnits(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Unit, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, u Unit) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).
		UpdateUnit(ctx, db.UpdateUnitParams{
			TenantID:      tid,
			ID:            u.ID,
			NameEn:        u.NameEN,
			NameFr:        u.NameFR,
			Status:        string(u.Status),
			ArchivedAt:    u.ArchivedAt,
			DecidedAt:     u.DecidedAt,
			Version:       int32(u.Version),
			UpdatedAt:     u.UpdatedAt,
			ParentID:      u.ParentID,
			EstablishedOn: u.Established,
			Colour:        colour(u.Colour),
		})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

// Reparent rewrites the closure rows of a unit whose parent changed (after Update).
func (PGStore) Reparent(ctx context.Context, unit, parent uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	if err := q.DetachClosure(ctx, db.DetachClosureParams{TenantID: tid, UnitID: unit}); err != nil {
		return err
	}
	return q.AttachClosure(ctx, db.AttachClosureParams{TenantID: tid, UnitID: unit, ParentID: parent})
}

// Structure lists every faculty, school and department, ordered by code.
func (PGStore) Structure(ctx context.Context, withArchived bool) ([]Unit, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListStructure(ctx, db.ListStructureParams{TenantID: tid, WithArchived: withArchived})
	if err != nil {
		return nil, err
	}
	out := make([]Unit, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) CountActiveChildren(ctx context.Context, parent uuid.UUID) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountActiveChildren(ctx, db.CountActiveChildrenParams{TenantID: tid, ParentID: &parent})
	return int(n), err
}

func (PGStore) ByCodes(ctx context.Context, codes []string) ([]Unit, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListUnitsByCodes(ctx, db.ListUnitsByCodesParams{TenantID: tid, Codes: codes})
	if err != nil {
		return nil, err
	}
	out := make([]Unit, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func types(ts []Type) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = string(t)
	}
	return out
}

func one(r db.OrgUnit, err error) (Unit, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Unit{}, ErrNotFound
	}
	if err != nil {
		return Unit{}, err
	}
	return fromRow(r), nil
}

func fromRow(r db.OrgUnit) Unit {
	return Unit{ID: r.ID, Type: Type(r.Type), Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr, ParentID: r.ParentID,
		Status: Status(r.Status), Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt,
		ProposedBy: r.ProposedBy, DecidedAt: r.DecidedAt, Details: Details{Established: r.EstablishedOn, Colour: deref(r.Colour)}}
}

func colour(c string) *string {
	if c == "" {
		return nil
	}
	return &c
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
