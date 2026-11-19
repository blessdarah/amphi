package roles

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditAssign       audit.Action = "role.assign"
	AuditChangeEnd    audit.Action = "role.change_end"
	AuditRevoke       audit.Action = "role.revoke"
	AuditHeadPropose  audit.Action = "role.head.propose"
	AuditHeadConfirm  audit.Action = "role.head.confirm"
	AuditHeadDecline  audit.Action = "role.head.decline"
	AuditHeadWithdraw audit.Action = "role.head.withdraw"
)
