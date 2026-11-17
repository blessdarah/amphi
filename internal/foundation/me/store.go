package me

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/me/db"
	"unisys/internal/platform/apperr"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) SetLocale(ctx context.Context, userID uuid.UUID, locale string) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	p := db.UpdateLocaleParams{TenantID: tid, UserID: userID}
	if locale != "" {
		p.Locale = &locale
	}
	_, err = db.New(database.Conn(ctx)).UpdateLocale(ctx, p)
	return err
}

func (PGStore) Account(ctx context.Context, userID uuid.UUID) (Me, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Me{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetAccount(ctx, db.GetAccountParams{TenantID: tid, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Me{}, apperr.Unauthorized() // the identity middleware found it a moment ago
	}
	if err != nil {
		return Me{}, err
	}
	m := Me{UserID: r.ID, PersonID: r.PersonID, Status: r.Status, GivenNames: r.GivenNames, FamilyName: r.FamilyName}
	if r.Locale != nil {
		m.Locale = *r.Locale
	}
	return m, nil
}
