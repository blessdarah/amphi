package institution

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/institution/db"
	"unisys/internal/platform/apperr"
)

// PGStore goes through the SECURITY DEFINER functions of migration 00009, which act only on
// the tenant in app.tenant_id: the app role can't read or write tenants directly.
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Profile(ctx context.Context) (Profile, error) {
	r, err := db.New(database.Conn(ctx)).GetCurrentProfile(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, apperr.NotFound(apperr.CodeNotFound)
	}
	if err != nil {
		return Profile{}, err
	}
	return Profile{
		ID:        r.ID,
		Slug:      r.Slug,
		NameEN:    r.NameEn,
		NameFR:    r.NameFr,
		Kind:      r.Kind,
		Status:    Status(r.Status),
		Locale:    r.DefaultLocale,
		TimeZone:  r.TimeZone,
		CreatedAt: r.CreatedAt,
	}, nil
}

func (PGStore) Activate(ctx context.Context) (bool, error) {
	return db.New(database.Conn(ctx)).ActivateCurrent(ctx)
}
