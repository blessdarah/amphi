package rules

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/database"
	"unisys/internal/foundation/rules/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, v Version) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	doc, err := json.Marshal(v.Rules)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertVersion(ctx, db.InsertVersionParams{
		ID: v.ID, TenantID: tid, FacultyID: v.FacultyID, FromYear: int32(v.FromYear), Status: string(v.Status),
		Rules: doc, Origin: string(v.Origin), CopiedFrom: v.CopiedFrom, Version: int32(v.Version), CreatedAt: v.CreatedAt,
	})
	if database.IsUniqueViolation(err) {
		return ErrOpenChange
	}
	return err
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Version{}, err
	}
	return fromRow(db.New(database.Conn(ctx)).GetVersion(ctx, db.GetVersionParams{TenantID: tid, ID: id}))
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Version{}, err
	}
	return fromRow(db.New(database.Conn(ctx)).GetVersionForUpdate(ctx, db.GetVersionForUpdateParams{TenantID: tid, ID: id}))
}

func fromRow(r db.AcademicRuleVersion, err error) (Version, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	v := Version{ID: r.ID, FacultyID: r.FacultyID, FromYear: int(r.FromYear), Status: Status(r.Status), Origin: Origin(r.Origin),
		CopiedFrom: r.CopiedFrom, Reason: r.Reason, ProposedBy: r.ProposedBy, ProposedAt: r.ProposedAt, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, Comment: r.Comment, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.Number != nil {
		v.Number = int(*r.Number)
	}
	if r.Minor != nil {
		v.Minor = int(*r.Minor)
	}
	if err := json.Unmarshal(r.Rules, &v.Rules); err != nil {
		return Version{}, err
	}
	return v, nil
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListVersionsParams{TenantID: tid, Scope: string(f.Scope), FacultyID: f.FacultyID, After: f.After, RowLimit: int32(limit)}
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListVersions(ctx, p)
	return fromRows(rows, err)
}

func (PGStore) Approved(ctx context.Context) ([]Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListApproved(ctx, tid)
	return fromRows(rows, err)
}

func fromRows(rows []db.AcademicRuleVersion, err error) ([]Version, error) {
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(rows))
	for _, r := range rows {
		v, err := fromRow(r, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, v Version) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	doc, err := json.Marshal(v.Rules)
	if err != nil {
		return err
	}
	p := db.UpdateVersionParams{TenantID: tid, ID: v.ID, FromYear: int32(v.FromYear), Status: string(v.Status), Rules: doc,
		Reason: v.Reason, ProposedBy: v.ProposedBy, ProposedAt: v.ProposedAt, DecidedBy: v.DecidedBy, DecidedAt: v.DecidedAt,
		Comment: v.Comment, Version: int32(v.Version), UpdatedAt: v.UpdatedAt}
	if v.Status == StatusApproved {
		n, m := int32(v.Number), int32(v.Minor)
		p.Number, p.Minor = &n, &m
	}
	n, err := db.New(database.Conn(ctx)).UpdateVersion(ctx, p)
	if database.IsUniqueViolation(err) {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && strings.Contains(pe.ConstraintName, "_year") {
			return ErrYearTaken
		}
		return ErrStaleVersion // two approvals numbered at once: the caller retries
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) Delete(ctx context.Context, v Version) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).DeleteVersion(ctx, db.DeleteVersionParams{TenantID: tid, ID: v.ID, Version: int32(v.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) NextNumber(ctx context.Context) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).NextNumber(ctx, tid)
	return int(n), err
}

func (PGStore) NextMinor(ctx context.Context, number int) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).NextMinor(ctx, db.NextMinorParams{TenantID: tid, Number: ptr(int32(number))})
	return int(n), err
}

func ptr[T any](v T) *T { return &v }
