package calendar

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/ids"
)

type AdminDeps struct {
	Tx        Tx
	Store     AdminStore
	Faculties Faculties
	Access    access.Authorizer
	Read      *Service // for Today in the institution's time zone
}

// Admin manages the calendar (A-05). Who:
//   - calendar.manage (Director of Academic Affairs): years, semesters, the institution's
//     windows, closures; publish and close. Also sees draft years.
//   - calendar.override (a Dean, over their faculty; the Director of Academic Affairs
//     everywhere): a faculty's own windows (BR-FND-005).
//   - Everyone signed in reads published and closed years.
//
// Every write locks the year, checks access and the year's version, applies the rule to
// the whole calendar, saves the one row that changed plus the year's new version, then
// audits and publishes an event, in one transaction.
type Admin struct{ d AdminDeps }

func NewAdmin(d AdminDeps) *Admin { return &Admin{d: d} }

// CreateYear starts a draft year, blank or copied from another year with every date shifted
// (US-M01-11).
func (s *Admin) CreateYear(ctx context.Context, code string, startsOn, endsOn time.Time, copyFrom *uuid.UUID) (Year, error) {
	var y Year
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.CalendarManage, nil); err != nil {
			return err
		}
		now := time.Now()
		var err error
		if copyFrom != nil {
			src, err := s.d.Store.LoadYear(ctx, *copyFrom, false)
			if err != nil {
				return err
			}
			if y, err = src.Copy(ids.New(), code, startsOn, ids.New, now); err != nil {
				return err
			}
		} else if y, err = NewYear(ids.New(), code, startsOn, endsOn, now); err != nil {
			return err
		}
		if err := s.d.Store.InsertYear(ctx, y); err != nil {
			return err
		}
		err = s.d.Tx.Batch(ctx, func(ctx context.Context) error {
			for _, sem := range y.Semesters {
				if err := s.d.Store.InsertSemester(ctx, y.ID, sem); err != nil {
					return err
				}
			}
			for _, w := range y.Windows {
				if err := s.d.Store.InsertWindow(ctx, w); err != nil {
					return err
				}
			}
			for _, c := range y.Closures {
				if err := s.d.Store.InsertClosure(ctx, y.ID, c); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		reason := ""
		if copyFrom != nil {
			reason = "copied from " + copyFrom.String()
		}
		return s.record(ctx, "calendar.year.create", EventYearCreated, nil, y, reason)
	})
	return y, err
}

// GetYear returns a whole calendar. Drafts need calendar.manage.
func (s *Admin) GetYear(ctx context.Context, id uuid.UUID) (Year, error) {
	var y Year
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := signedIn(ctx); err != nil {
			return err
		}
		var err error
		if y, err = s.d.Store.LoadYear(ctx, id, false); err != nil {
			return err
		}
		if y.Status == YearDraft && !s.can(ctx, access.CalendarManage) {
			return ErrYearNotFound // a draft doesn't exist for anyone else yet
		}
		return nil
	})
	return y, err
}

// ListYears lists years, newest first. Drafts only for calendar.manage.
func (s *Admin) ListYears(ctx context.Context, status *YearStatus) ([]Year, error) {
	var out []Year
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := signedIn(ctx); err != nil {
			return err
		}
		var err error
		out, err = s.d.Store.ListYears(ctx, status, s.can(ctx, access.CalendarManage))
		return err
	})
	return out, err
}

// EditYear changes a draft year's code or dates.
func (s *Admin) EditYear(ctx context.Context, id uuid.UUID, version int, code *string, startsOn, endsOn *time.Time) (Year, error) {
	return s.change(ctx, id, version, access.CalendarManage, nil, "calendar.year.update", EventYearChanged, "",
		func(_ context.Context, y *Year) error { return y.EditHeader(code, startsOn, endsOn) })
}

// Publish makes a draft visible to all; the event notifies every active user (PRD acceptance).
func (s *Admin) Publish(ctx context.Context, id uuid.UUID, version int) (Year, error) {
	return s.change(ctx, id, version, access.CalendarManage, nil, "calendar.year.publish", EventYearPublished, "",
		func(_ context.Context, y *Year) error { return y.Publish(time.Now()) })
}

// Close makes a year that has ended read-only.
func (s *Admin) Close(ctx context.Context, id uuid.UUID, version int) (Year, error) {
	return s.change(ctx, id, version, access.CalendarManage, nil, "calendar.year.close", EventYearClosed, "",
		func(ctx context.Context, y *Year) error { return y.Close(s.d.Read.Today(ctx), time.Now()) })
}

// DeleteYear removes a draft year with everything in it.
func (s *Admin) DeleteYear(ctx context.Context, id uuid.UUID, version int) error {
	return s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		y, err := s.locked(ctx, id, version, access.CalendarManage, nil)
		if err != nil {
			return err
		}
		if err := y.CanDelete(); err != nil {
			return err
		}
		if err := s.d.Store.DeleteYear(ctx, id); err != nil {
			return err
		}
		gone := y
		gone.Version++
		return s.record(ctx, "calendar.year.delete", EventYearChanged, &y, gone, "")
	})
}

// AddSemester adds a semester to a draft year (BR-FND-004).
func (s *Admin) AddSemester(ctx context.Context, yearID uuid.UUID, version int, in SemesterInput) (Year, error) {
	return s.change(ctx, yearID, version, access.CalendarManage, nil, "calendar.semester.create", EventYearChanged, "",
		func(ctx context.Context, y *Year) error {
			sem, err := y.AddSemester(ids.New(), in)
			if err != nil {
				return err
			}
			return s.d.Store.InsertSemester(ctx, y.ID, sem)
		})
}

// UpdateSemester changes a semester of a draft year.
func (s *Admin) UpdateSemester(ctx context.Context, yearID, semesterID uuid.UUID, version int, in SemesterInput) (Year, error) {
	return s.change(ctx, yearID, version, access.CalendarManage, nil, "calendar.semester.update", EventYearChanged, "",
		func(ctx context.Context, y *Year) error {
			sem, err := y.UpdateSemester(semesterID, in)
			if err != nil {
				return err
			}
			return s.d.Store.UpdateSemester(ctx, sem)
		})
}

// RemoveSemester removes a semester (and its windows) from a draft year.
func (s *Admin) RemoveSemester(ctx context.Context, yearID, semesterID uuid.UUID, version int) (Year, error) {
	return s.change(ctx, yearID, version, access.CalendarManage, nil, "calendar.semester.delete", EventYearChanged, "",
		func(ctx context.Context, y *Year) error {
			if err := y.RemoveSemester(semesterID); err != nil {
				return err
			}
			return s.d.Store.DeleteSemester(ctx, semesterID)
		})
}

// AddWindow adds the institution's window (calendar.manage) or a faculty's override
// (calendar.override over that faculty).
func (s *Admin) AddWindow(ctx context.Context, yearID uuid.UUID, version int, in WindowInput) (Year, error) {
	act, scope := windowAccess(in.FacultyID)
	return s.change(ctx, yearID, version, act, scope, "calendar.window.create", EventYearChanged, "",
		func(ctx context.Context, y *Year) error {
			if in.FacultyID != nil {
				if ok, err := s.d.Faculties.IsActiveFaculty(ctx, *in.FacultyID); err != nil {
					return err
				} else if !ok {
					return ErrUnknownFaculty
				}
			}
			w, err := y.AddWindow(ids.New(), in)
			if err != nil {
				return err
			}
			return s.d.Store.InsertWindow(ctx, w)
		})
}

// ChangeWindow moves a window's dates. Changing one that has opened needs a reason; it is
// audited with the old and new dates, and an event tells the people affected (BR-FND-006).
func (s *Admin) ChangeWindow(ctx context.Context, yearID, windowID uuid.UUID, version int, startsOn, endsOn *time.Time, reason string) (Year, error) {
	var notify *WindowChangedEvent
	y, err := s.windowChange(ctx, yearID, windowID, version, "calendar.window.update", reason,
		func(ctx context.Context, y *Year) error {
			today := s.d.Read.Today(ctx)
			before, after, err := y.ChangeWindow(windowID, startsOn, endsOn, reason, today)
			if err != nil {
				return err
			}
			if y.Status == YearPublished && before.Opened(today) {
				notify = &WindowChangedEvent{YearID: y.ID, WindowID: after.ID, Type: after.Type, FacultyID: after.FacultyID,
					OldEndsOn: day(before.EndsOn), NewEndsOn: day(after.EndsOn), Reason: reason}
			}
			return s.d.Store.UpdateWindow(ctx, after)
		},
		func(ctx context.Context, y Year) error {
			if notify == nil {
				return nil
			}
			notify.YearVersion = y.Version
			return outbox.Publish(ctx, *notify, int64(y.Version)*10+1) // shares the year's sequence space
		})
	return y, err
}

// RemoveWindow removes a window that hasn't opened yet.
func (s *Admin) RemoveWindow(ctx context.Context, yearID, windowID uuid.UUID, version int) (Year, error) {
	return s.windowChange(ctx, yearID, windowID, version, "calendar.window.delete", "",
		func(ctx context.Context, y *Year) error {
			if _, err := y.RemoveWindow(windowID, s.d.Read.Today(ctx)); err != nil {
				return err
			}
			return s.d.Store.DeleteWindow(ctx, windowID)
		}, nil)
}

// AddClosure records a public holiday or closure (US-M01-16).
func (s *Admin) AddClosure(ctx context.Context, yearID uuid.UUID, version int, in ClosureInput) (Year, error) {
	return s.change(ctx, yearID, version, access.CalendarManage, nil, "calendar.closure.create", EventYearChanged, "",
		func(ctx context.Context, y *Year) error {
			c, err := y.AddClosure(ids.New(), in)
			if err != nil {
				return err
			}
			return s.d.Store.InsertClosure(ctx, y.ID, c)
		})
}

// RemoveClosure removes a public holiday or closure.
func (s *Admin) RemoveClosure(ctx context.Context, yearID, closureID uuid.UUID, version int) (Year, error) {
	return s.change(ctx, yearID, version, access.CalendarManage, nil, "calendar.closure.delete", EventYearChanged, "",
		func(ctx context.Context, y *Year) error {
			if err := y.RemoveClosure(closureID); err != nil {
				return err
			}
			return s.d.Store.DeleteClosure(ctx, closureID)
		})
}

// windowChange loads the year first to learn whose window it is, so a Dean can change only
// their faculty's override and the institution's windows need calendar.manage.
func (s *Admin) windowChange(ctx context.Context, yearID, windowID uuid.UUID, version int, action, reason string,
	apply func(ctx context.Context, y *Year) error, after func(ctx context.Context, y Year) error) (Year, error) {
	var y Year
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if y, err = s.d.Store.LoadYear(ctx, yearID, true); err != nil {
			return err
		}
		w, ok := y.Window(windowID)
		if !ok {
			return ErrWindowNotFound
		}
		act, scope := windowAccess(w.FacultyID)
		if err := s.require(ctx, act, scope); err != nil {
			return err
		}
		if y.Version != version {
			return ErrStaleVersion
		}
		before := y
		if err := apply(ctx, &y); err != nil {
			return err
		}
		if err := s.d.Store.SaveYear(ctx, y); err != nil {
			return err
		}
		if err := s.record(ctx, action, EventYearChanged, &before, y, reason); err != nil {
			return err
		}
		if after != nil {
			return after(ctx, y)
		}
		return nil
	})
	return y, err
}

func (s *Admin) change(ctx context.Context, id uuid.UUID, version int, act access.Action, scope *uuid.UUID,
	action, event, reason string, apply func(ctx context.Context, y *Year) error) (Year, error) {
	var y Year
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if y, err = s.locked(ctx, id, version, act, scope); err != nil {
			return err
		}
		before := y
		if err := apply(ctx, &y); err != nil {
			return err
		}
		if err := s.d.Store.SaveYear(ctx, y); err != nil {
			return err
		}
		return s.record(ctx, action, event, &before, y, reason)
	})
	return y, err
}

func (s *Admin) locked(ctx context.Context, id uuid.UUID, version int, act access.Action, scope *uuid.UUID) (Year, error) {
	y, err := s.d.Store.LoadYear(ctx, id, true)
	if err != nil {
		return Year{}, err
	}
	if err := s.require(ctx, act, scope); err != nil {
		return Year{}, err
	}
	if y.Version != version {
		return Year{}, ErrStaleVersion
	}
	return y, nil
}

func (s *Admin) require(ctx context.Context, act access.Action, scope *uuid.UUID) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "calendar", OrgUnit: scope})
}

func (s *Admin) can(ctx context.Context, act access.Action) bool {
	d, err := s.d.Access.Can(ctx, act, access.Resource{Type: "calendar"})
	return err == nil && d.Allowed
}

// windowAccess: the institution's windows need calendar.manage; a faculty's override needs
// calendar.override over that faculty.
func windowAccess(faculty *uuid.UUID) (access.Action, *uuid.UUID) {
	if faculty == nil {
		return access.CalendarManage, nil
	}
	return access.CalendarOverride, faculty
}

// record audits the year before and after and publishes the year event. Its sequence is the
// year's version times ten, so a window event (version*10+1) in the same change fits after it.
func (s *Admin) record(ctx context.Context, action, event string, before *Year, after Year, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "academic_year", after.ID, b, after, reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, YearEvent{Type: event, YearID: after.ID, Code: after.Code, Status: after.Status,
		Version: after.Version}, int64(after.Version)*10)
}

func signedIn(ctx context.Context) error {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return apperr.Unauthorized()
	}
	return nil
}

// OpenWindows lists what is open today for anyone signed in (US-M01-15).
func (s *Admin) OpenWindows(ctx context.Context, t *WindowType, faculty *uuid.UUID) ([]Window, error) {
	var out []Window
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := signedIn(ctx); err != nil {
			return err
		}
		var err error
		out, err = s.d.Read.OpenWindows(ctx, t, faculty)
		return err
	})
	return out, err
}
