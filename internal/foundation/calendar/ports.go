package calendar

import (
	"context"
	"time"
)

type Store interface {
	YearOn(ctx context.Context, day time.Time) (AcademicYear, error)
}
