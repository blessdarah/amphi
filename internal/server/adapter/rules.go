package adapter

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/rules"
)

// RulesFaculties adapts orgunit.Directory → rules.Faculties: an override belongs to an active
// faculty or school.
func RulesFaculties(d *orgunit.Directory) rules.Faculties { return rulesFaculties{d} }

type rulesFaculties struct{ d *orgunit.Directory }

func (f rulesFaculties) IsFaculty(ctx context.Context, id uuid.UUID) (bool, error) {
	t, ok, err := f.d.UnitKind(ctx, id)
	return ok && (t == orgunit.TypeFaculty || t == orgunit.TypeSchool), err
}

// RulesCalendar adapts calendar.Directory → rules.Calendar: the current academic year is the
// start year of the year covering today, or this calendar year when none does.
func RulesCalendar(d *calendar.Directory) rules.Calendar { return rulesCalendar{d} }

type rulesCalendar struct{ d *calendar.Directory }

func (c rulesCalendar) CurrentYear(ctx context.Context) (int, error) {
	y, err := c.d.CurrentYear(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return c.d.Today(ctx).Year(), nil
	}
	if err != nil {
		return 0, err
	}
	return y.StartsOn.Year(), nil
}
