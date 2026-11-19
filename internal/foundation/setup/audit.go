package setup

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditFinish audit.Action = "setup.finish"
)
