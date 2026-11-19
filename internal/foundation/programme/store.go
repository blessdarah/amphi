package programme

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/programme/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (s PGStore) Insert(ctx context.Context, p Programme) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertProgramme(ctx, db.InsertProgrammeParams{
		ID: p.ID, TenantID: tid, DepartmentID: p.DepartmentID, Code: p.Code, NameEn: p.NameEN, NameFr: p.NameFR,
		Cycle: string(p.Cycle), QualificationEn: p.QualEN, QualificationFr: p.QualFR,
		Levels: int32(p.Levels), TotalCredits: int32(p.TotalCredits), Mode: string(p.Mode),
		MinSemesterCredits: i32(p.MinSemesterCredits), MaxSemesterCredits: i32(p.MaxSemesterCredits),
		Status: string(p.Status), Version: int32(p.Version), ActivatedAt: p.ActivatedAt, CreatedAt: p.CreatedAt,
	})
	if database.IsUniqueViolation(err) { // unique (tenant_id, code)
		return ErrCodeTaken
	}
	if err != nil {
		return err
	}
	return s.writeLists(ctx, tid, p, false)
}

// writeLists writes the options and contributing departments, replacing any there were.
func (PGStore) writeLists(ctx context.Context, tid uuid.UUID, p Programme, replace bool) error {
	q := db.New(database.Conn(ctx))
	if replace {
		if err := q.DeleteOptions(ctx, db.DeleteOptionsParams{TenantID: tid, ProgrammeID: p.ID}); err != nil {
			return err
		}
		if err := q.DeleteContributors(ctx, db.DeleteContributorsParams{TenantID: tid, ProgrammeID: p.ID}); err != nil {
			return err
		}
	}
	for _, o := range p.Options {
		if err := q.InsertOption(ctx, db.InsertOptionParams{TenantID: tid, ProgrammeID: p.ID, Code: o.Code,
			NameEn: o.NameEN, NameFr: o.NameFR, FromLevel: int32(o.FromLevel)}); err != nil {
			return err
		}
	}
	for _, d := range p.Contributors {
		if err := q.InsertContributor(ctx, db.InsertContributorParams{TenantID: tid, ProgrammeID: p.ID, DepartmentID: d}); err != nil {
			return err
		}
	}
	return nil
}

func (s PGStore) Get(ctx context.Context, id uuid.UUID) (Programme, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Programme{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetProgramme(ctx, db.GetProgrammeParams{TenantID: tid, ID: id})
	return s.full(ctx, tid, r, err)
}

func (s PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Programme, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Programme{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetProgrammeForUpdate(ctx, db.GetProgrammeForUpdateParams{TenantID: tid, ID: id})
	return s.full(ctx, tid, r, err)
}

// full loads a programme's options and contributing departments.
func (PGStore) full(ctx context.Context, tid uuid.UUID, r db.Programme, err error) (Programme, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Programme{}, ErrNotFound
	}
	if err != nil {
		return Programme{}, err
	}
	p := fromRow(r)
	q := db.New(database.Conn(ctx))
	opts, err := q.ListOptions(ctx, db.ListOptionsParams{TenantID: tid, ProgrammeID: p.ID})
	if err != nil {
		return Programme{}, err
	}
	for _, o := range opts {
		p.Options = append(p.Options, Option{Code: o.Code, NameEN: o.NameEn, NameFR: o.NameFr, FromLevel: int(o.FromLevel)})
	}
	if p.Contributors, err = q.ListContributors(ctx, db.ListContributorsParams{TenantID: tid, ProgrammeID: p.ID}); err != nil {
		return Programme{}, err
	}
	return p, nil
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Programme, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListProgrammesParams{TenantID: tid, DepartmentID: f.DepartmentID, After: f.After, RowLimit: int32(limit)}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	if f.Cycle != nil {
		c := string(*f.Cycle)
		p.Cycle = &c
	}
	if f.Query != "" {
		q := escapeLike(f.Query)
		p.Q = &q
	}
	rows, err := db.New(database.Conn(ctx)).ListProgrammes(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Programme, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (s PGStore) Update(ctx context.Context, p Programme) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateProgramme(ctx, db.UpdateProgrammeParams{
		TenantID: tid, ID: p.ID, NameEn: p.NameEN, NameFr: p.NameFR, Cycle: string(p.Cycle),
		QualificationEn: p.QualEN, QualificationFr: p.QualFR, Levels: int32(p.Levels), TotalCredits: int32(p.TotalCredits),
		Mode: string(p.Mode), MinSemesterCredits: i32(p.MinSemesterCredits), MaxSemesterCredits: i32(p.MaxSemesterCredits),
		Status: string(p.Status), ActivatedAt: p.ActivatedAt, ClosedAt: p.ClosedAt, RetiredAt: p.RetiredAt,
		Version: int32(p.Version), UpdatedAt: p.UpdatedAt,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return s.writeLists(ctx, tid, p, true)
}

func (PGStore) Delete(ctx context.Context, p Programme) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).DeleteProgramme(ctx, db.DeleteProgrammeParams{TenantID: tid, ID: p.ID, Version: int32(p.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) CountOpenInDepartment(ctx context.Context, department uuid.UUID) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountOpenInDepartment(ctx, db.CountOpenInDepartmentParams{TenantID: tid, DepartmentID: department})
	return int(n), err
}

func (PGStore) TakenCodes(ctx context.Context, codes []string) ([]string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).TakenCodes(ctx, db.TakenCodesParams{TenantID: tid, Codes: codes})
}

func fromRow(r db.Programme) Programme {
	return Programme{
		ID: r.ID, DepartmentID: r.DepartmentID, Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr,
		Cycle: Cycle(r.Cycle), QualEN: r.QualificationEn, QualFR: r.QualificationFr,
		Levels: int(r.Levels), TotalCredits: int(r.TotalCredits), Mode: Mode(r.Mode),
		MinSemesterCredits: intp(r.MinSemesterCredits), MaxSemesterCredits: intp(r.MaxSemesterCredits),
		Options: []Option{}, Contributors: []uuid.UUID{},
		Status: Status(r.Status), Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ActivatedAt: r.ActivatedAt, ClosedAt: r.ClosedAt, RetiredAt: r.RetiredAt,
	}
}

func i32(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func intp(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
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

func (PGStore) CountOpenByDepartment(ctx context.Context) (map[uuid.UUID]int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountOpenByDepartment(ctx, tid)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.DepartmentID] = int(r.Programmes)
	}
	return out, nil
}

func (PGStore) IDsInDepartment(ctx context.Context, department uuid.UUID) ([]uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).IDsInDepartment(ctx, db.IDsInDepartmentParams{TenantID: tid, DepartmentID: department})
}
