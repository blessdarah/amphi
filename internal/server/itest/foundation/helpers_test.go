//go:build integration

package foundation

import (
	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// Short names for the harness (internal/server/servertest), so tests read as before the move.
type (
	App    = server.App
	caller = servertest.Caller
)

var (
	integrationApp  = servertest.Start
	as              = servertest.As
	seedID          = servertest.SeedID
	asTenant        = servertest.AsTenant
	tenantBySlug    = servertest.TenantBySlug
	connQueryRow    = servertest.QueryRow
	letters         = servertest.Letters
	clone           = servertest.Clone
	throwawaySchool = servertest.ThrowawaySchool
	owner           = servertest.Owner
	addPeople       = servertest.AddPeople
	licenceModules  = servertest.LicenceModules
)
