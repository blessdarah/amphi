// Package calendar is the slice of foundation (M01) that other modules need today:
// the current academic year and "today" in the institution's time zone.
// TODO(M01): windows (registration, add/drop) and the window.closed gate.
package calendar

import (
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type AcademicYear struct {
	ID       uuid.UUID
	Code     string // "2026/27"
	StartsOn time.Time
	EndsOn   time.Time
}

var ErrNoCurrentYear = apperr.NotFound("calendar.no_current_year")
