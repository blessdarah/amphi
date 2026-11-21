package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/orgunit"
)

// CalendarFaculties adapts orgunit.Directory → calendar.Faculties (Dean overrides).
func CalendarFaculties(d *orgunit.Directory) calendar.Faculties { return calendarFaculties{d} }

type calendarFaculties struct{ d *orgunit.Directory }

func (f calendarFaculties) IsActiveFaculty(ctx context.Context, id uuid.UUID) (bool, error) {
	t, ok, err := f.d.UnitKind(ctx, id)
	return ok && (t == orgunit.TypeFaculty || t == orgunit.TypeSchool), err
}
