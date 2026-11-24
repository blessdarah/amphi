package registration

import (
	"unisys/internal/platform/apperr"
)

var (
	ErrNotFound           = apperr.NotFound("registration.not_found")
	ErrNotStudent         = apperr.NotFound("registration.not_a_student")
	ErrNoSemester         = apperr.NotFound("registration.no_semester")
	ErrNotOpenYet         = apperr.Conflict("registration.not_open_yet")
	ErrStale              = apperr.Conflict("registration.stale_version")
	ErrAlreadyRegistered  = apperr.Conflict("registration.already_registered")
	ErrUseAddDrop         = apperr.Conflict("registration.use_add_drop")
	ErrNotRegistered      = apperr.Conflict("registration.not_registered")
	ErrLineNotFound       = apperr.NotFound("registration.line_not_found")
	ErrOfferingNotOpen    = apperr.Invalid("registration.offering_not_open", nil)
	ErrKeyReused          = apperr.Invalid("registration.idempotency_key_reused", nil)
	ErrOfferingNotFound   = apperr.NotFound("offering.not_found")
	ErrOfferingStale      = apperr.Conflict("offering.stale_version")
	ErrOfferingExists     = apperr.Conflict("offering.group_taken")
	ErrOfferingPublished  = apperr.Conflict("offering.published")
	ErrCourseNotActive    = apperr.Invalid("offering.course_not_active", nil)
	ErrUnknownCourse      = apperr.Invalid("offering.unknown_course", nil)
	ErrUnknownLecturer    = apperr.Invalid("offering.unknown_lecturer", nil)
	ErrSemesterNotFound   = apperr.NotFound("offering.semester_not_found")
	ErrExceptionNotFound  = apperr.NotFound("registration.exception_not_found")
	ErrExceptionStale     = apperr.Conflict("registration.exception_stale")
	ErrExceptionDecided   = apperr.Conflict("registration.exception_decided")
	ErrExceptionPending   = apperr.Conflict("registration.exception_pending")
	ErrLateNotNeeded      = apperr.Conflict("registration.late_not_needed")
	ErrOverCreditNotAbove = apperr.Invalid("registration.over_credit_not_above", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"registration.not_found", "registration.not_a_student", "registration.no_semester",
	"registration.not_open_yet", "registration.stale_version", "registration.already_registered", "registration.use_add_drop",
	"registration.not_registered", "registration.line_not_found", "registration.offering_not_open",
	"registration.idempotency_key_reused", "registration.course_already_added", "registration.line_locked",
	"registration.clash", "registration.credits_out_of_range", "registration.offering_full",
	"registration.exception_not_found", "registration.exception_stale", "registration.exception_decided",
	"registration.exception_pending", "registration.late_not_needed", "registration.over_credit_not_above",
	"offering.not_found", "offering.stale_version", "offering.group_taken", "offering.published", "offering.course_not_active",
	"offering.unknown_course", "offering.unknown_lecturer", "offering.semester_not_found", "offering.wrong_status",
	"offering.no_lecturer", "offering.capacity_below_taken", "offering.has_students", "offering.nothing_to_do"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongOfferingStatus(s OfferingStatus) error {
	return apperr.Invalid("offering.wrong_status", map[string]any{"status": s})
}

// OfferingFull: the group has no seat left.
func OfferingFull(o Offering) error {
	return apperr.Invalid("registration.offering_full", map[string]any{"course": o.CourseCode, "group": o.Group})
}
