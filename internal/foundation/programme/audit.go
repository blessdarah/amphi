package programme

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditCreate   audit.Action = "programme.create"
	AuditUpdate   audit.Action = "programme.update"
	AuditActivate audit.Action = "programme.activate"
	AuditClose    audit.Action = "programme.close"
	AuditRetire   audit.Action = "programme.retire"
	AuditDelete   audit.Action = "programme.delete"
)
