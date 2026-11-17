package campus

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/campus/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, c Campus) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertCampus(ctx, db.InsertCampusParams{ID: c.ID, TenantID: tid, Code: c.Code,
		NameEn: c.NameEN, NameFr: c.NameFR, Town: c.Town, TimeZone: c.TimeZone, Status: string(c.Status),
		Version: int32(c.Version), CreatedAt: c.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrCodeTaken
	}
	return err
}

func (PGStore) Get(ctx context.Context, id uuid.UUID, lock bool) (Campus, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Campus{}, err
	}
	q := db.New(database.Conn(ctx))
	if lock {
		if err := q.LockCampus(ctx, db.LockCampusParams{TenantID: tid, ID: id}); err != nil {
			return Campus{}, err
		}
	}
	r, err := q.GetCampus(ctx, db.GetCampusParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Campus{}, ErrNotFound
	}
	if err != nil {
		return Campus{}, err
	}
	return from(db.ListCampusesRow(r)), nil
}

func (PGStore) List(ctx context.Context, status *Status) ([]Campus, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListCampusesParams{TenantID: tid}
	if status != nil {
		s := string(*status)
		p.Status = &s
	}
	rows, err := db.New(database.Conn(ctx)).ListCampuses(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Campus, 0, len(rows))
	for _, r := range rows {
		out = append(out, from(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, c Campus) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateCampus(ctx, db.UpdateCampusParams{TenantID: tid, ID: c.ID,
		NameEn: c.NameEN, NameFr: c.NameFR, Town: c.Town, TimeZone: c.TimeZone, Status: string(c.Status),
		ArchivedAt: c.ArchivedAt, Version: int32(c.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) UnitCampuses(ctx context.Context, unit uuid.UUID) ([]Campus, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).UnitCampuses(ctx, db.UnitCampusesParams{TenantID: tid, UnitID: unit})
	if err != nil {
		return nil, err
	}
	out := make([]Campus, 0, len(rows))
	for _, r := range rows {
		out = append(out, from(db.ListCampusesRow(r)))
	}
	return out, nil
}

func (PGStore) SetUnitCampuses(ctx context.Context, unit uuid.UUID, campuses []uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	if err := q.ClearUnitCampuses(ctx, db.ClearUnitCampusesParams{TenantID: tid, UnitID: unit}); err != nil {
		return err
	}
	for _, c := range campuses {
		if err := q.AddUnitCampus(ctx, db.AddUnitCampusParams{TenantID: tid, UnitID: unit, CampusID: c}); err != nil {
			return err
		}
	}
	return nil
}

func from(r db.ListCampusesRow) Campus {
	return Campus{ID: r.ID, Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr, Town: r.Town, TimeZone: r.TimeZone,
		Status: Status(r.Status), Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ArchivedAt: r.ArchivedAt, Units: int(r.Units)}
}
