package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/lifecycle/student"
)

// StudentCalendar adapts calendar.Directory → student.Calendar.
func StudentCalendar(d *calendar.Directory) student.Calendar { return studentCalendar{d} }

type studentCalendar struct{ d *calendar.Directory }

func (a studentCalendar) CurrentYearID(ctx context.Context) (uuid.UUID, error) {
	y, err := a.d.CurrentYear(ctx)
	return y.ID, err
}
