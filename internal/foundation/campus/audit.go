package campus

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditCreate       audit.Action = "campus.create"
	AuditUpdate       audit.Action = "campus.update"
	AuditArchive      audit.Action = "campus.archive"
	AuditReactivate   audit.Action = "campus.reactivate"
	AuditMakeMain     audit.Action = "campus.make_main"
	AuditUnitCampuses audit.Action = "orgunit.campuses"
)
