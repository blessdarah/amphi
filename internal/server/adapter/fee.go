package adapter

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
)

// FeeHolds adapts hold.Directory → fee.HoldReader.
func FeeHolds(d *hold.Directory) fee.HoldReader { return feeHolds{d} }

type feeHolds struct{ d *hold.Directory }

func (a feeHolds) ListActive(ctx context.Context, studentID uuid.UUID) ([]fee.ActiveHold, error) {
	hs, err := a.d.ListActive(ctx, studentID)
	if err != nil {
		return nil, err
	}
	out := make([]fee.ActiveHold, 0, len(hs))
	for _, h := range hs {
		out = append(out, fee.ActiveHold{Kind: string(h.Kind), SourceType: h.SourceType, SourceRef: h.SourceRef, Since: h.PlacedAt})
	}
	return out, nil
}

// FeeCalendar adapts calendar.Directory → fee.CalendarReader.
func FeeCalendar(d *calendar.Directory) fee.CalendarReader { return feeCalendar{d} }

type feeCalendar struct{ d *calendar.Directory }

func (a feeCalendar) CurrentYear(ctx context.Context) (fee.AcademicYear, error) {
	y, err := a.d.CurrentYear(ctx)
	return fee.AcademicYear{ID: y.ID, Code: y.Code}, err
}

func (a feeCalendar) Today(ctx context.Context) time.Time { return a.d.Today(ctx) }
