package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
)

// ErrNoAccount: the token is valid but no active user in this tenant has that subject → 403.
var ErrNoAccount = errors.New("identity: no active account for subject")

type User struct {
	ID       uuid.UUID
	PersonID uuid.UUID
	Locale   string
}

// Users looks up accounts. Must run inside database.Tx (RLS scopes it to the tenant).
type Users struct{}

func (Users) BySubject(ctx context.Context, tenantID uuid.UUID, subject string) (User, error) {
	var u User
	var locale *string
	err := database.Conn(ctx).QueryRow(ctx,
		`select id, person_id, locale from users
		 where tenant_id = $1 and oidc_subject = $2 and status = 'active'`, tenantID, subject).
		Scan(&u.ID, &u.PersonID, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoAccount
	}
	if locale != nil {
		u.Locale = *locale
	}
	return u, err
}
