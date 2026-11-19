package course

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditCreate audit.Action = "course.create"
	AuditUpdate audit.Action = "course.update"
	AuditRetire audit.Action = "course.retire"
	AuditDelete audit.Action = "course.delete"
)
