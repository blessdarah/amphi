//go:build integration

package finance

import (
	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// Short names for the harness (internal/server/servertest), so tests read as before the move.
type (
	App = server.App
)

var (
	integrationApp = servertest.Start
	tenantBySlug   = servertest.TenantBySlug
	connQueryRow   = servertest.QueryRow
)
