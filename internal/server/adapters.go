package server

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
)

// Tiny adapters where a consumer's port ≠ the provider's method shape.
// Ports are defined by the consumer; the provider just exposes plain methods.
// (*student.Directory satisfies fee.StudentDirectory directly, so it needs none.)

// feeHolds adapts hold.Service → fee.HoldReader.
type feeHolds struct{ s *hold.Service }

func (a feeHolds) ListActive(ctx context.Context, studentID uuid.UUID) ([]fee.ActiveHold, error) {
	hs, err := a.s.ListActive(ctx, studentID)
	if err != nil {
		return nil, err
	}
	out := make([]fee.ActiveHold, 0, len(hs))
	for _, h := range hs {
		out = append(out, fee.ActiveHold{Kind: string(h.Kind), SourceType: h.SourceType, SourceRef: h.SourceRef, Since: h.PlacedAt})
	}
	return out, nil
}

// feeCalendar adapts calendar.Service → fee.CalendarReader.
type feeCalendar struct{ c *calendar.Service }

func (a feeCalendar) CurrentYear(ctx context.Context) (fee.AcademicYear, error) {
	y, err := a.c.CurrentYear(ctx)
	return fee.AcademicYear{ID: y.ID, Code: y.Code}, err
}
func (a feeCalendar) Today(ctx context.Context) time.Time { return a.c.Today(ctx) }

// studentCalendar adapts calendar.Service → student.Calendar.
type studentCalendar struct{ c *calendar.Service }

func (a studentCalendar) CurrentYearID(ctx context.Context) (uuid.UUID, error) {
	y, err := a.c.CurrentYear(ctx)
	return y.ID, err
}
