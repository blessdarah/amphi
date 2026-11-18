package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
)

// ErrNoAccount: the token is valid but no user in this tenant has that subject → 403.
var ErrNoAccount = errors.New("identity: no account for subject")

// ErrAccountDisabled: the account exists but is suspended or deactivated (A-04) → 403.
var ErrAccountDisabled = errors.New("identity: account suspended or deactivated")

type User struct {
	ID       uuid.UUID
	PersonID uuid.UUID
	Locale   string
	Invited  bool // first sign-in: the middleware activates the account (A-04)
}

// Users looks up accounts. Must run inside database.Tx (RLS scopes it to the tenant).
type Users struct{}

func (Users) BySubject(ctx context.Context, tenantID uuid.UUID, subject string) (User, error) {
	var u User
	var locale *string
	var status string
	err := database.Conn(ctx).QueryRow(ctx,
		`select id, person_id, locale, status from users
		 where tenant_id = $1 and oidc_subject = $2`, tenantID, subject).
		Scan(&u.ID, &u.PersonID, &locale, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoAccount
	}
	if err != nil {
		return User{}, err
	}
	switch status {
	case "active":
	case "invited":
		u.Invited = true
	default: // suspended, deactivated
		return User{}, ErrAccountDisabled
	}
	if locale != nil {
		u.Locale = *locale
	}
	return u, nil
}

// Activate marks an invited account active at its first sign-in (A-04: invited → active).
// Must run inside database.Tx. A no-op when it is already active.
func (Users) Activate(ctx context.Context, tenantID, userID uuid.UUID) error {
	_, err := database.Conn(ctx).Exec(ctx,
		`update users set status = 'active', activated_at = now(), invite_expires_at = null, version = version + 1
		 where tenant_id = $1 and id = $2 and status = 'invited'`, tenantID, userID)
	return err
}

// ByID finds an account by id, for web sessions: the same status rules as BySubject.
// Must run inside database.Tx.
func (Users) ByID(ctx context.Context, tenantID, userID uuid.UUID) (User, error) {
	var u User
	var locale *string
	var status string
	err := database.Conn(ctx).QueryRow(ctx,
		`select id, person_id, locale, status from users where tenant_id = $1 and id = $2`, tenantID, userID).
		Scan(&u.ID, &u.PersonID, &locale, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoAccount
	}
	if err != nil {
		return User{}, err
	}
	switch status {
	case "active":
	case "invited":
		u.Invited = true
	default:
		return User{}, ErrAccountDisabled
	}
	if locale != nil {
		u.Locale = *locale
	}
	return u, nil
}
