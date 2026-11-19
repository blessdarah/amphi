package roles

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
)

// The directory is a read model over the assignments for the web app's Roles & permissions
// and Scopes pages (A-02, Paper P0-02): who holds what, by name, and how many hold each role.
// Same rights as List: role.read (BR-ACCESS-013).

// Holder is an assignment with the names a page shows.
type Holder struct {
	Assignment
	GivenNames, FamilyName string
	UnitCode, UnitType     string // empty for an institution-wide role
	UnitNameEN, UnitNameFR string
	GrantedByName          string
	RevokedByName          string
}

// Name is the holder's full name.
func (h Holder) Name() string { return h.GivenNames + " " + h.FamilyName }

// UnitName is the unit's name in the given locale.
func (h Holder) UnitName(locale string) string {
	if locale == "fr" {
		return h.UnitNameFR
	}
	return h.UnitNameEN
}

// Summary is one catalogue role with how many people hold it now and its latest change.
type Summary struct {
	Role
	Holders   int
	ChangedAt *time.Time
	ChangedBy string
}

// Holders lists assignments with names, newest first (role.read).
func (s *Service) Holders(ctx context.Context, f Filter, limit int) ([]Holder, error) {
	var out []Holder
	err := s.read(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.d.Store.Holders(ctx, f, s.d.Clock.Now(), limit)
		return err
	})
	return out, err
}

// Summaries is the catalogue with holder counts and latest changes (role.read).
func (s *Service) Summaries(ctx context.Context) ([]Summary, error) {
	var out []Summary
	err := s.read(ctx, func(ctx context.Context) error {
		counts, changes, err := s.d.Store.Summary(ctx, s.d.Clock.Now())
		if err != nil {
			return err
		}
		out = make([]Summary, 0, len(Catalogue))
		for _, r := range Catalogue {
			sum := Summary{Role: r, Holders: counts[r.Key]}
			if c, ok := changes[r.Key]; ok {
				at := c.At
				sum.ChangedAt, sum.ChangedBy = &at, c.By
			}
			out = append(out, sum)
		}
		return nil
	})
	return out, err
}

// CanAssign reports whether the caller may grant and revoke roles (role.assign), so pages
// show the actions only to them. The service checks again on each change.
func (s *Service) CanAssign(ctx context.Context) bool {
	if signedIn(ctx) != nil {
		return false
	}
	ok := false
	_ = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		ok = access.Require(ctx, s.d.Access, access.RoleAssign, access.Resource{Type: "role_assignment"}) == nil
		return nil
	})
	return ok
}

// CanRead reports whether the caller may see everyone's roles (role.read).
func (s *Service) CanRead(ctx context.Context) bool {
	if signedIn(ctx) != nil {
		return false
	}
	ok := false
	_ = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		ok = access.Require(ctx, s.d.Access, access.RoleRead, access.Resource{Type: "role_assignment"}) == nil
		return nil
	})
	return ok
}

func (s *Service) read(ctx context.Context, fn func(ctx context.Context) error) error {
	if err := signedIn(ctx); err != nil {
		return err
	}
	return s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.RoleRead, access.Resource{Type: "role_assignment"}); err != nil {
			return err
		}
		return fn(ctx)
	})
}

// Change is the latest grant or revoke of a role.
type Change struct {
	At time.Time
	By string
}

// Person is one person with an account, for the Assign-a-role drawer and the preview (role.read).
func (s *Service) Person(ctx context.Context, user uuid.UUID) (Person, error) {
	var p Person
	err := s.read(ctx, func(ctx context.Context) error {
		var err error
		p, err = s.d.Store.User(ctx, user)
		return err
	})
	return p, err
}

// Keys are the catalogue's role keys, to keep record roles (student) out of a list.
func Keys() []string {
	out := make([]string, 0, len(Catalogue))
	for _, r := range Catalogue {
		out = append(out, r.Key)
	}
	return out
}
