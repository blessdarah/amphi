package staff

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists staff members: persons, users and staff_members (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, m Member) error
	Get(ctx context.Context, userID uuid.UUID) (Member, error)          // ErrNotFound
	GetForUpdate(ctx context.Context, userID uuid.UUID) (Member, error) // locks the account row
	List(ctx context.Context, f Filter, limit int) ([]Member, error)
	Update(ctx context.Context, m Member) error // ErrStaleVersion unless still at m.Version-1
	StaffNumberTaken(ctx context.Context, number string, except uuid.UUID) (bool, error)
	EmailTaken(ctx context.Context, email string, except uuid.UUID) (bool, error)
	Names(ctx context.Context, people []uuid.UUID) (map[uuid.UUID]string, error) // staff only
}

// Login is what the identity provider holds about a staff member.
type Login struct {
	Username, Email        string
	GivenNames, FamilyName string
	Locale                 string
}

// IdentityProvider is where staff sign in (ADR-006: Keycloak, one realm per school). Every
// call names the realm, which is the school's slug. These calls go over the network, so
// the service makes them outside long transactions, and undoes CreateLogin when saving fails.
type IdentityProvider interface {
	CreateLogin(ctx context.Context, realm string, l Login) (subject string, err error) // ErrLoginExists
	SendInvite(ctx context.Context, realm, subject string, lifetime time.Duration) error
	UpdateLogin(ctx context.Context, realm, subject string, l Login) error // ErrLoginExists
	SetEnabled(ctx context.Context, realm, subject string, enabled bool) error
	DeleteLogin(ctx context.Context, realm, subject string) error
}

// ErrLoginExists: the provider already has a login with that username or email.
var ErrLoginExists = errors.New("staff: login already exists at the identity provider")

// Roles ends a person's role assignments when their account is deactivated (M04, A-02).
type Roles interface {
	// EndAllFor revokes every current assignment of the user, in the caller's transaction,
	// and returns how many it ended. It refuses (role.last_holder) when the person is the
	// last current holder of a critical role.
	EndAllFor(ctx context.Context, userID uuid.UUID, reason string) (int, error)
}
