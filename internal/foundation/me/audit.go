package me

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditLocale audit.Action = "user.locale"
)
