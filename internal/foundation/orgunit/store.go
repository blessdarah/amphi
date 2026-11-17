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
		ParentID: u.ParentID, Status: string(u.Status), Version: int32(u.Version), CreatedAt: u.CreatedAt,
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" { // unique (tenant_id, code)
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
		Type:     string(f.Type),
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
			TenantID:   tid,
			ID:         u.ID,
			NameEn:     u.NameEN,
			NameFr:     u.NameFR,
			Status:     string(u.Status),
			ArchivedAt: u.ArchivedAt,
			Version:    int32(u.Version),
			UpdatedAt:  u.UpdatedAt,
		})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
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
		Status: Status(r.Status), Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt}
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
