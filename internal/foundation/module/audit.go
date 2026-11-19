package module

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditEnable  audit.Action = "module.enable"
	AuditDisable audit.Action = "module.disable"
)
