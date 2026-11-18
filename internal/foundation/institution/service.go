package institution

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/ids"
	"unisys/internal/tenancy"
)

type Deps struct {
	Tx        Tx
	Store     Store
	Structure Structure
	Students  Students
	Cache     TenantCache // may be nil
	Access    access.Authorizer
	Clock     clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// View is the profile with the go-live checklist, computed when read.
type View struct {
	Profile Profile
	Checks  []Check
	// MatriculeLocked: a format is set and students already hold matricules in it, so it
	// can't change any more (BR-FND-007).
	MatriculeLocked bool
}

// Get returns the current school's profile and, while it is onboarding, the readiness checks.
// Anyone signed in can read it.
func (s *Service) Get(ctx context.Context) (View, error) {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return View{}, apperr.Unauthorized()
	}
	var v View
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		if v.Profile, err = s.d.Store.Profile(ctx); err != nil {
			return err
		}
		if v.MatriculeLocked, err = s.matriculeLocked(ctx, v.Profile); err != nil {
			return err
		}
		if v.Profile.Status != StatusOnboarding {
			return nil // the checklist only matters until the school goes live
		}
		v.Checks, err = s.checks(ctx)
		return err
	})
	return v, err
}

// Update edits the profile (US-M01-01, 02, 04). Registrar fields need institution.profile.manage,
// technical settings institution.settings.manage (system administrator); an edit touching both
// needs both. version is the profile's version as last read (0 before the first edit). An edit
// that changes nothing writes nothing and returns the profile as it is.
func (s *Service) Update(ctx context.Context, version int, c Changes) (View, error) {
	if !c.HasProfileFields() && !c.HasSettings() {
		return View{}, ErrNoChanges
	}
	var v View
	var tenantChanged bool
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		before, err := s.d.Store.Profile(ctx)
		if err != nil {
			return err
		}
		if c.HasProfileFields() {
			if err := s.requireProfile(ctx, before); err != nil {
				return err
			}
		}
		if c.HasSettings() {
			if err := access.Require(ctx, s.d.Access, access.InstitutionSettingsManage, access.Resource{Type: "tenant"}); err != nil {
				return err
			}
		}
		if before.Version != version {
			return ErrStaleVersion
		}
		locked := false
		if c.MatriculeFormat != nil {
			if locked, err = s.matriculeLocked(ctx, before); err != nil {
				return err
			}
		}
		after, changed, err := before.Edit(c, locked, s.d.Clock.Now())
		if err != nil {
			return err
		}
		if len(changed) > 0 {
			if after.ProfileID == uuid.Nil { // first edit: the profile row is created now
				after.ProfileID = ids.New()
			}
			var by *uuid.UUID
			if a, ok := actor.From(ctx); ok && a.Kind == actor.KindUser {
				by = &a.UserID
			}
			if ok, err := s.d.Store.SaveProfile(ctx, after, before.Version, by); err != nil {
				return err
			} else if !ok {
				return ErrStaleVersion
			}
			if tenantChanged = TenantFieldsChanged(changed); tenantChanged {
				if err := s.d.Store.UpdateTenant(ctx, after); err != nil {
					return err
				}
			}
			if err := audit.Record(ctx, "institution.update", "tenant", after.ID, before, after, ""); err != nil {
				return err
			}
			ev := ProfileUpdated{TenantID: after.ID, ProfileID: after.ProfileID, Version: after.Version, Changed: changed}
			if err := outbox.Publish(ctx, ev, int64(after.Version)); err != nil {
				return err
			}
		}
		v.Profile = after
		if v.MatriculeLocked, err = s.matriculeLocked(ctx, after); err != nil {
			return err
		}
		if after.Status == StatusOnboarding {
			v.Checks, err = s.checks(ctx)
		}
		return err
	})
	if err != nil {
		return View{}, err
	}
	if tenantChanged && s.d.Cache != nil { // names, language and time zone are cached per tenant
		s.d.Cache.Forget(v.Profile.ID)
	}
	return v, nil
}

// PreviewMatricule shows what a format gives before it is saved (US-M01-02): the first,
// second and 412th student of a faculty entering this year (in the institution's time
// zone). Example codes are used unless the caller passes real ones. Anyone signed in.
func (s *Service) PreviewMatricule(ctx context.Context, format, facultyCode, programmeCode string) (string, []string, error) {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return "", nil, apperr.Unauthorized()
	}
	if facultyCode == "" {
		facultyCode = "SC"
	}
	if programmeCode == "" {
		programmeCode = "BSC-CSC"
	}
	now := s.d.Clock.Now()
	if t, ok := tenancy.From(ctx); ok && t.TimeZone != nil {
		now = now.In(t.TimeZone)
	}
	return SampleMatricules(format, now.Year(), facultyCode, programmeCode)
}

// matriculeLocked: a format is set and some student already holds a matricule. Call inside a Tx.
func (s *Service) matriculeLocked(ctx context.Context, p Profile) (bool, error) {
	if p.MatriculeFormat == "" || s.d.Students == nil {
		return false, nil
	}
	return s.d.Students.AnyStudents(ctx)
}

// GoLive takes the school from onboarding to active (one way). From then on structural
// changes such as new faculties are proposals for the VC (see orgunit.Service.CreateFaculty).
//
// This instance's tenant cache is cleared after the commit so its next request sees the new
// status; other instances see it once their cache entry expires (60 s, internal/server/infra.go).
func (s *Service) GoLive(ctx context.Context, reason string) (View, error) {
	var v View
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.InstitutionGoLive, access.Resource{Type: "tenant"}); err != nil {
			return err
		}
		before, err := s.d.Store.Profile(ctx)
		if err != nil {
			return err
		}
		var checks []Check
		if before.Status == StatusOnboarding { // no point checking a school that can't go live
			if checks, err = s.checks(ctx); err != nil {
				return err
			}
		}
		after, err := before.GoLive(checks)
		if err != nil {
			return err
		}
		// The function only flips a row that is still onboarding, so of two concurrent calls one wins.
		if changed, err := s.d.Store.Activate(ctx); err != nil {
			return err
		} else if !changed {
			return ErrNotOnboarding
		}
		if err := audit.Record(ctx, string(access.InstitutionGoLive), "tenant", after.ID, before, after,
			strings.TrimSpace(reason)); err != nil {
			return err
		}
		v = View{Profile: after, Checks: checks}
		// Going live happens once per tenant, so the aggregate sequence is always 1.
		return outbox.Publish(ctx, WentLive{TenantID: after.ID, Slug: after.Slug, At: s.d.Clock.Now()}, 1)
	})
	if err != nil {
		return View{}, err
	}
	if s.d.Cache != nil {
		s.d.Cache.Forget(v.Profile.ID)
	}
	return v, nil
}

// checks runs the go-live checklist, in a fixed order. Call inside a Tx.
// To add a check: a name in institution.go, a port method, and a line here.
func (s *Service) checks(ctx context.Context) ([]Check, error) {
	list := []struct {
		name string
		run  func(context.Context) (bool, error)
	}{
		{CheckActiveFaculty, s.d.Structure.HasActiveFaculty},
		{CheckActiveDepartment, s.d.Structure.HasActiveDepartment},
		{CheckAcademicYearPublished, s.d.Structure.HasPublishedYear},
	}
	out := make([]Check, 0, len(list))
	for _, c := range list {
		ok, err := c.run(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, Check{Name: c.name, OK: ok})
	}
	return out, nil
}

// requireProfile: the registrar edits the profile. While the school is still onboarding, the
// system administrator may too: the set-up wizard (A-01, Paper P0-01) has the first
// administrator give the school its name, identity and conventions before anyone else exists.
func (s *Service) requireProfile(ctx context.Context, p Profile) error {
	res := access.Resource{Type: "tenant"}
	err := access.Require(ctx, s.d.Access, access.InstitutionProfileManage, res)
	if err != nil && p.Status == StatusOnboarding {
		if access.Require(ctx, s.d.Access, access.InstitutionSettingsManage, res) == nil {
			return nil
		}
	}
	return err
}

// SetLogo replaces the school's logo (A-01 step 2). Same rights as the profile.
func (s *Service) SetLogo(ctx context.Context, l Logo) (Logo, error) {
	l, err := l.Check()
	if err != nil {
		return Logo{}, err
	}
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		p, err := s.d.Store.Profile(ctx)
		if err != nil {
			return err
		}
		if err := s.requireProfile(ctx, p); err != nil {
			return err
		}
		if a, ok := actor.From(ctx); ok && a.Kind == actor.KindUser {
			l.UpdatedBy = &a.UserID
		}
		l.UpdatedAt = s.d.Clock.Now()
		if err := s.d.Store.SaveLogo(ctx, p.ID, l); err != nil {
			return err
		}
		return audit.Record(ctx, "institution.logo", "tenant", p.ID, nil,
			map[string]any{"fileName": l.FileName, "contentType": l.ContentType, "size": len(l.Bytes)}, "")
	})
	return l, err
}

// Logo is the school's logo, for anyone (it is on public pages). ErrNoLogo until one is set.
func (s *Service) Logo(ctx context.Context) (Logo, error) {
	var l Logo
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		p, err := s.d.Store.Profile(ctx)
		if err != nil {
			return err
		}
		l, err = s.d.Store.Logo(ctx, p.ID)
		return err
	})
	return l, err
}
