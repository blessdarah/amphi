//go:build integration

package web

import (
	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// Short names for the harness (internal/server/servertest), so tests read as before the move.
type (
	App = server.App
)

var (
	integrationApp  = servertest.Start
	as              = servertest.As
	seedID          = servertest.SeedID
	asTenant        = servertest.AsTenant
	tenantBySlug    = servertest.TenantBySlug
	letters         = servertest.Letters
	throwawaySchool = servertest.ThrowawaySchool
	owner           = servertest.Owner
	addPeople       = servertest.AddPeople
	licenceModules  = servertest.LicenceModules
)
