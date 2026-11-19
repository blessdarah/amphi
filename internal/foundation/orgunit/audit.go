package orgunit

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditCreate  audit.Action = "orgunit.create"
	AuditPropose audit.Action = "orgunit.propose"
	AuditApprove audit.Action = "orgunit.approve"
	AuditRefuse  audit.Action = "orgunit.refuse"
	AuditEdit    audit.Action = "orgunit.edit"
	AuditMove    audit.Action = "orgunit.move"
	AuditArchive audit.Action = "orgunit.archive"
)
