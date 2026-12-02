//go:build integration

package server

import (
	"context"
	"net/http"
	"unisys/internal/foundation/auditlog"

	"unisys/internal/database"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/setup"
	"unisys/internal/foundation/staff"
	"unisys/internal/gate"
	"unisys/internal/identity"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/lifecycle/student"
	"unisys/internal/outbox"
	"unisys/internal/platform/telemetry"
	"unisys/internal/tenancy"
)

// What integration tests (internal/server/servertest, internal/server/itest) reach inside the
// app for. Built only with the integration tag, so none of it is in the binaries.

// DB is the app's database: tests read audit and outbox rows through it.
func (a *App) DB() *database.DB { return a.db }

// TenantByHost resolves a school the way the middleware does.
func (a *App) TenantByHost(ctx context.Context, host string) (tenancy.Tenant, error) {
	return a.inf.tenants.ByHost(ctx, host)
}

// Tenants is the tenant resolver (the outbox dispatcher loads schools through it).
func (a *App) Tenants() *tenancy.PGResolver { return a.inf.tenants }

// Metrics is what Prometheus would scrape from this app.
func (a *App) Metrics() http.Handler { return telemetry.MetricsHandler(a.metrics) }

// Services are the services some tests call directly, past HTTP.
type Services struct {
	Roles       *roles.Service
	Campus      *campus.Service
	Orgunit     *orgunit.Service
	Institution *institution.Service
	Modules     *module.Service
	Setup       *setup.Service
	Gates       *gate.Registry
}

func (a *App) Services() Services {
	return Services{Roles: a.roles, Campus: a.campus, Orgunit: a.orgunit, Institution: a.institution, Modules: a.modules,
		Setup: a.setup, Gates: a.gates}
}

// UsePaymentFakes replaces the payment gateway and file store and rebuilds the router.
func (a *App) UsePaymentFakes(g payment.Gateway, f payment.Files) {
	a.payment = newPayment(a, a.inf, g, f)
	a.handler = newRouter(a.cfg, a.inf, a)
}

// Holds is the holds service, for tests that run its jobs directly.
func (a *App) Holds() *hold.Service { return a.hold }

// Payments is the payment service, for tests that run its jobs and subscribers directly.
func (a *App) Payments() *payment.Service { return a.payment }

// Deliver hands one event to its subscribers in their own transactions, as the dispatcher does,
// without claiming it (a worker running locally may claim it first).
func (a *App) Deliver(ctx context.Context, e outbox.Envelope) error {
	for _, sub := range a.registry.For(e.Type) {
		if err := a.db.Tx(ctx, func(ctx context.Context) error { return sub.Handler(ctx, e) }); err != nil {
			return err
		}
	}
	return nil
}

// UseVerifier replaces the token verifier and rebuilds the router (tests sign in without an IdP).
func (a *App) UseVerifier(v identity.Verifier) {
	a.inf.auth = v
	a.handler = newRouter(a.cfg, a.inf, a)
}

// UseIdentityProvider replaces the identity provider staff invites go to, and rebuilds the
// staff service and the router around it.
func (a *App) UseIdentityProvider(p staff.IdentityProvider) {
	a.inf.identityProvider = p
	a.staff = newStaff(a, a.inf)
	a.student = newStudent(a, a.inf)
	a.admission = newAdmission(a, a.inf)
	a.handler = newRouter(a.cfg, a.inf, a)
}

// Fees is the fee service, for tests that run its jobs and subscribers directly.
func (a *App) Fees() *fee.Service { return a.fee }

// Admissions is the admissions service, for tests that run its jobs directly.
func (a *App) Admissions() *admission.Service { return a.admission }

// Students is the student service, for tests that run its subscribers directly.
func (a *App) Students() *student.Service { return a.student }

// AuditJobs builds the audit log's storage jobs around a stand-in archive (tests), with the
// app's database and clock.
func (a *App) AuditJobs(archive auditlog.Archive, hotMonths int) *auditlog.Jobs {
	return auditlog.NewJobs(auditlog.JobDeps{Tx: a.inf.db, Partitions: auditlog.PoolPartitions{Pool: a.inf.db.Pool()},
		Schools: moduleTenants{db: a.inf.db, tenants: a.inf.tenants}, Archive: archive, Clock: a.inf.clock, HotMonths: hotMonths})
}
