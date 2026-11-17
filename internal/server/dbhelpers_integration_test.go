//go:build integration

package server

import (
	"context"

	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
)

func connQueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return database.Conn(ctx).QueryRow(ctx, sql, args...)
}
