package calendar

import (
	"context"
	"time"

	"github.com/google/uuid"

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

// OpenWindows lists the windows open today in published years, as one faculty sees them:
// a Dean's override replaces the institution's window of the same type (BR-FND-005).
// faculty nil: the institution's windows. Offered to other modules ("is window X open for
// unit Y now?", A-05) and to the API. Call inside a Tx.
func (s *Service) OpenWindows(ctx context.Context, t *WindowType, faculty *uuid.UUID) ([]Window, error) {
	return s.store.OpenWindows(ctx, s.Today(ctx), t, faculty)
}

// IsOpen reports whether a window of type t is open today for a faculty. Call inside a Tx.
func (s *Service) IsOpen(ctx context.Context, t WindowType, faculty *uuid.UUID) (bool, error) {
	ws, err := s.OpenWindows(ctx, &t, faculty)
	return len(ws) > 0, err
}

// HasPublishedYear is offered to the go-live checks. Call inside a Tx.
func (s *Service) HasPublishedYear(ctx context.Context) (bool, error) {
	return s.store.HasPublishedYear(ctx)
}
