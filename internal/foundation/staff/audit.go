package staff

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditInvite       audit.Action = "staff.invite"
	AuditUpdate       audit.Action = "staff.update"
	AuditResendInvite audit.Action = "staff.resend_invite"
	AuditSuspend      audit.Action = "staff.suspend"
	AuditReactivate   audit.Action = "staff.reactivate"
	AuditDeactivate   audit.Action = "staff.deactivate"
)
