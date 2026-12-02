package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"unisys/db"
	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/comms/notification"
	"unisys/internal/database"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/auditlog"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/files"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/rules"
	"unisys/internal/foundation/setup"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/operations/facility"
	"unisys/internal/operations/helpdesk"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/spreadsheet"
)

// StartupChecks run before serving. Any failure → exit non-zero.
func (a *App) StartupChecks(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	pool := a.db.Pool()
	if err := a.db.Ping(ctx); err != nil {
		return fmt.Errorf("startup: database unreachable: %w", err)
	}
	var errs []error
	if err := database.RoleIsSafe(ctx, pool); err != nil {
		errs = append(errs, err)
	}
	if got, err := database.SchemaVersion(ctx, pool); err != nil {
		errs = append(errs, fmt.Errorf("schema version: %w (run migrate up)", err))
	} else if want := db.LatestVersion(); got != want {
		errs = append(errs, fmt.Errorf("schema at version %d, binary expects %d", got, want))
	}
	if tables, err := database.UnprotectedTenantTables(ctx, pool); err != nil {
		errs = append(errs, err)
	} else if len(tables) > 0 {
		errs = append(errs, fmt.Errorf("tables with tenant_id but no forced RLS policy: %v", tables))
	}
	if err := a.gates.Validate(); err != nil {
		errs = append(errs, err)
	}
	if err := notification.CheckTemplates([]string{"en", "fr"}, i18n.T); err != nil {
		errs = append(errs, err)
	}
	if err := a.registry.Validate(eventCatalogue()); err != nil {
		errs = append(errs, err)
	}
	if miss := i18n.Missing(i18nKeys(a)); len(miss) > 0 {
		errs = append(errs, fmt.Errorf("i18n keys missing: %v", miss))
	}
	// TODO: object store bucket reachable; OIDC discovery for the platform issuer (warn only).
	if len(errs) > 0 {
		return fmt.Errorf("startup checks failed: %w", errors.Join(errs...))
	}
	slog.Info("startup checks passed", "schema_version", db.LatestVersion())
	return nil
}

func i18nKeys(a *App) []string {
	keys := []string{
		string(apperr.CodeInternal), string(apperr.CodeNotFound), string(apperr.CodeAccessDenied),
		string(apperr.CodeUnauthorized), string(apperr.CodeGateBlocked), string(apperr.CodeConflict),
		string(apperr.CodeTenantMismatch), string(apperr.CodeTenantUnavailable), string(apperr.CodeIdempotencyReused),
		string(apperr.CodeBadRequest), string(apperr.CodeNotImplemented),
	}
	keys = append(keys, string(apperr.CodeNoAccount), string(apperr.CodeAccountDisabled),
		"fee.no_invoice", "student.not_found", "calendar.no_current_year",
		"hold.registration", "hold.registration.unpaid_instalment", "hold.documents", "hold.results")
	keys = append(keys, fee.StructureErrorCodes...)
	keys = append(keys, fee.ScholarshipErrorCodes...)
	keys = append(keys, "fee.item.penalty", "fee.line.penalty")
	keys = append(keys, payment.ErrorCodes...)
	keys = append(keys, auditlog.ErrorCodes...)
	keys = append(keys, registration.ErrorCodes...)
	keys = append(keys, notification.ErrorCodes...)
	keys = append(keys, notification.TemplateKeys()...)
	for _, item := range fee.ItemCodes {
		keys = append(keys, "fee.item."+item)
	}
	keys = append(keys, course.ErrorCodes...)
	keys = append(keys, orgunit.ErrorCodes...)
	keys = append(keys, programme.ErrorCodes...)
	keys = append(keys, curriculum.ErrorCodes...)
	keys = append(keys, rules.ErrorCodes...)
	keys = append(keys, marks.ErrorCodes...)
	keys = append(keys, results.ErrorCodes...)
	keys = append(keys, transcript.ErrorCodes...)
	keys = append(keys, roles.ErrorCodes...)
	keys = append(keys, staff.ErrorCodes...)
	keys = append(keys, calendar.ErrorCodes...)
	keys = append(keys, campus.ErrorCodes...)
	keys = append(keys, module.ErrorCodes...)
	keys = append(keys, roles.NameKeys()...)
	keys = append(keys, spreadsheet.ErrorCodes...)
	keys = append(keys, institution.ErrorCodes...)
	keys = append(keys, setup.ErrorCodes...)
	keys = append(keys, student.ErrorCodes...)
	keys = append(keys, admission.ErrorCodes...)
	keys = append(keys, files.ErrorCodes...)
	keys = append(keys, hold.ErrorCodes...) // finance/hold (M17 second slice)
	keys = append(keys, hold.ReasonKeys()...)
	keys = append(keys, hold.HowKeys()...)
	keys = append(keys, facility.ErrorCodes...) // operations (M26, M27)
	keys = append(keys, helpdesk.ErrorCodes...)
	return append(keys, a.gates.ReasonKeys()...)
}
