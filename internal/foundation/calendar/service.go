package calendar

import (
	"context"
	"time"

	"unisys/internal/platform/clock"
	"unisys/internal/tenancy"
)

type Service struct {
	store Store
	clock clock.Clock
}

func NewService(s Store, c clock.Clock) *Service { return &Service{store: s, clock: c} }

// Today is the current date in the tenant's time zone, as midnight UTC (a civil date).
func (s *Service) Today(ctx context.Context) time.Time {
	loc := clock.Douala
	if t, ok := tenancy.From(ctx); ok && t.TimeZone != nil {
		loc = t.TimeZone
	}
	y, m, d := s.clock.Now().In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// CurrentYear is the academic year containing Today. Call inside a Tx.
func (s *Service) CurrentYear(ctx context.Context) (AcademicYear, error) {
	return s.store.YearOn(ctx, s.Today(ctx))
}
