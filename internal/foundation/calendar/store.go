package calendar

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/calendar/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) YearOn(ctx context.Context, day time.Time) (AcademicYear, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return AcademicYear{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetYearOn(ctx, db.GetYearOnParams{TenantID: tid, OnDate: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return AcademicYear{}, ErrNoCurrentYear
	}
	if err != nil {
		return AcademicYear{}, err
	}
	return AcademicYear{ID: r.ID, Code: r.Code, StartsOn: r.StartsOn, EndsOn: r.EndsOn}, nil
}
