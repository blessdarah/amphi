package calendar

import "unisys/internal/audit"

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditYearCreate     audit.Action = "calendar.year.create"
	AuditYearUpdate     audit.Action = "calendar.year.update"
	AuditYearPublish    audit.Action = "calendar.year.publish"
	AuditYearClose      audit.Action = "calendar.year.close"
	AuditYearDelete     audit.Action = "calendar.year.delete"
	AuditSemesterCreate audit.Action = "calendar.semester.create"
	AuditSemesterUpdate audit.Action = "calendar.semester.update"
	AuditSemesterDelete audit.Action = "calendar.semester.delete"
	AuditWindowCreate   audit.Action = "calendar.window.create"
	AuditWindowUpdate   audit.Action = "calendar.window.update"
	AuditWindowDelete   audit.Action = "calendar.window.delete"
	AuditClosureCreate  audit.Action = "calendar.closure.create"
	AuditClosureDelete  audit.Action = "calendar.closure.delete"
)
