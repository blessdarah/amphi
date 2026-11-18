package institution

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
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
	p := Profile{
		ID:              r.ID,
		Slug:            r.Slug,
		NameEN:          r.NameEn,
		NameFR:          r.NameFr,
		Kind:            r.Kind,
		Status:          Status(r.Status),
		Locale:          r.DefaultLocale,
		TimeZone:        r.TimeZone,
		CreatedAt:       r.CreatedAt,
		ShortNameEN:     r.ShortNameEn,
		ShortNameFR:     r.ShortNameFr,
		Acronym:         r.Acronym,
		Contact:         Contact{Address: r.Address, Phone: r.Phone, Email: r.Email, Website: r.Website},
		BrandColour:     r.BrandColour,
		Currency:        r.Currency,
		MatriculeFormat: r.MatriculeFormat,
		Motto:           r.Motto,
		Country:         r.Country,
		Region:          r.Region,
		Version:         int(r.ProfileVersion),
		UpdatedAt:       r.ProfileUpdatedAt,
	}
	if r.ProfileID != nil {
		p.ProfileID = *r.ProfileID
	}
	return p, nil
}

func (PGStore) SaveProfile(ctx context.Context, p Profile, oldVersion int, by *uuid.UUID) (bool, error) {
	updated := time.Now()
	if p.UpdatedAt != nil {
		updated = *p.UpdatedAt
	}
	n, err := db.New(database.Conn(ctx)).SaveProfile(ctx, db.SaveProfileParams{
		ID: p.ProfileID, TenantID: p.ID,
		ShortNameEn: p.ShortNameEN, ShortNameFr: p.ShortNameFR, Acronym: p.Acronym,
		Address: p.Contact.Address, Phone: p.Contact.Phone, Email: p.Contact.Email, Website: p.Contact.Website,
		BrandColour: p.BrandColour, Currency: p.Currency, MatriculeFormat: p.MatriculeFormat,
		Motto: p.Motto, Country: p.Country, Region: p.Region,
		NewVersion: int32(p.Version), OldVersion: int32(oldVersion), UpdatedAt: updated, UpdatedBy: by,
	})
	return n == 1, err
}

func (PGStore) UpdateTenant(ctx context.Context, p Profile) error {
	ok, err := db.New(database.Conn(ctx)).UpdateCurrentTenant(ctx, db.UpdateCurrentTenantParams{
		NameEn: p.NameEN, NameFr: p.NameFR, DefaultLocale: p.Locale, TimeZone: p.TimeZone})
	if err == nil && !ok {
		return apperr.NotFound(apperr.CodeNotFound)
	}
	return err
}

func (PGStore) Activate(ctx context.Context) (bool, error) {
	return db.New(database.Conn(ctx)).ActivateCurrent(ctx)
}

func (PGStore) SaveLogo(ctx context.Context, tenant uuid.UUID, l Logo) error {
	return db.New(database.Conn(ctx)).SaveLogo(ctx, db.SaveLogoParams{TenantID: tenant, ContentType: l.ContentType,
		FileName: l.FileName, Bytes: l.Bytes, Sha256: l.SHA256, UpdatedAt: l.UpdatedAt, UpdatedBy: l.UpdatedBy})
}

func (PGStore) Logo(ctx context.Context, tenant uuid.UUID) (Logo, error) {
	r, err := db.New(database.Conn(ctx)).GetLogo(ctx, tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return Logo{}, ErrNoLogo
	}
	if err != nil {
		return Logo{}, err
	}
	return Logo{ContentType: r.ContentType, FileName: r.FileName, Bytes: r.Bytes, SHA256: r.Sha256, UpdatedAt: r.UpdatedAt}, nil
}
