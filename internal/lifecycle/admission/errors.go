package admission

import "unisys/internal/platform/apperr"

var (
	ErrIntakeNotFound       = apperr.NotFound("admission.intake_not_found")
	ErrApplicationNotFound  = apperr.NotFound("admission.application_not_found")
	ErrOfferNotFound        = apperr.NotFound("admission.offer_not_found")
	ErrListNotFound         = apperr.NotFound("admission.list_not_found")
	ErrDocumentNotFound     = apperr.NotFound("admission.document_not_found")
	ErrFileNotLinked        = apperr.NotFound("admission.file_not_linked")
	ErrStale                = apperr.Conflict(apperr.CodeConflict)
	ErrIntakeLocked         = apperr.Conflict("admission.intake_locked")   // only a draft changes (an open one: later dates)
	ErrDatesEarlier         = apperr.Conflict("admission.dates_earlier")   // an open intake's dates only move later
	ErrNoProgrammes         = apperr.Conflict("admission.no_programmes")   // opening needs one
	ErrCodeTaken            = apperr.Conflict("admission.code_taken")      // one intake per code
	ErrNotEditable          = apperr.Conflict("admission.not_editable")    // the applicant changes a draft only
	ErrNotAccepting         = apperr.Conflict("admission.intake_closed")   // the intake isn't taking applications
	ErrAlreadyApplied       = apperr.Conflict("admission.already_applied") // one application per person per intake
	ErrFeeRecorded          = apperr.Conflict("admission.fee_recorded")
	ErrFeeNotRecorded       = apperr.Conflict("admission.fee_not_recorded")
	ErrDocumentsNotVerified = apperr.Conflict("admission.documents_not_verified")
	ErrNoScore              = apperr.Conflict("admission.no_score")
	ErrListFrozen           = apperr.Conflict("admission.list_frozen") // the faculty's list is with the Dean or approved
	ErrListNotApproved      = apperr.Conflict("admission.list_not_approved")
	ErrLettersSent          = apperr.Conflict("admission.letters_sent")
	ErrNoPlaces             = apperr.Conflict("admission.no_places")
	ErrOfferExpired         = apperr.Conflict("admission.offer_expired")
	ErrEmailTaken           = apperr.Conflict("admission.email_taken")
	ErrUnknownProgramme     = apperr.Invalid("admission.unknown_programme", nil)
	ErrUnknownYear          = apperr.Invalid("admission.unknown_year", nil)
	ErrUnknownDocument      = apperr.Invalid("admission.unknown_document", nil)
	ErrNotInIntake          = apperr.Invalid("admission.not_in_intake", nil)
	ErrDuplicateChoice      = apperr.Invalid("admission.duplicate_choice", nil)
	ErrRouteConflict        = apperr.Invalid("admission.route_conflict", nil)
	ErrNotAChoice           = apperr.Invalid("admission.not_a_choice", nil)
	ErrReasonRequired       = apperr.Invalid("admission.reason_required", nil)
	ErrCommentRequired      = apperr.Invalid("admission.comment_required", nil)
	ErrOwnList              = &apperr.Error{Code: "admission.own_list", Status: 403}      // the sender never approves (BR-ACCESS-020)
	ErrPersonalData         = &apperr.Error{Code: "admission.personal_data", Status: 403} // applicant files hold personal data
	ErrIdentityDown         = &apperr.Error{Code: "admission.identity_provider_unavailable", Status: 502}
)

// ErrChoiceCount: 1 to max choices.
func ErrChoiceCount(max int) error {
	return apperr.Invalid("admission.choice_count", map[string]any{"max": max})
}

// ErrIncomplete lists what a draft still lacks.
func ErrIncomplete(missing []string) error {
	return apperr.Invalid("admission.incomplete", map[string]any{"missing": missing})
}

// ErrListNotReady: applications with a choice in the faculty still wait on a decision.
func ErrListNotReady(open int) error {
	return &apperr.Error{Code: "admission.list_not_ready", Status: 409, Params: map[string]any{"open": open}}
}

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"admission.intake_not_found", "admission.application_not_found", "admission.offer_not_found",
	"admission.list_not_found", "admission.document_not_found", "admission.file_not_linked", "admission.intake_locked",
	"admission.dates_earlier", "admission.no_programmes", "admission.code_taken", "admission.not_editable", "admission.intake_closed",
	"admission.already_applied", "admission.fee_recorded", "admission.fee_not_recorded", "admission.documents_not_verified",
	"admission.no_score", "admission.list_frozen", "admission.list_not_approved", "admission.letters_sent", "admission.no_places",
	"admission.offer_expired", "admission.email_taken", "admission.unknown_programme", "admission.unknown_year",
	"admission.unknown_document", "admission.not_in_intake", "admission.duplicate_choice", "admission.route_conflict",
	"admission.not_a_choice", "admission.reason_required", "admission.comment_required", "admission.own_list",
	"admission.personal_data", "admission.identity_provider_unavailable", "admission.choice_count", "admission.incomplete",
	"admission.list_not_ready", "admission.wrong_status"}
