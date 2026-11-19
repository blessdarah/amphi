package institution

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditUpdate audit.Action = "institution.update"
	AuditLogo   audit.Action = "institution.logo"
	AuditGoLive audit.Action = "institution.go_live"
)
