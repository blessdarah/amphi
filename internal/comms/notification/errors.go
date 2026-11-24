package notification

import (
	"fmt"
	"slices"

	"unisys/internal/audit"
	"unisys/internal/platform/apperr"
)

var (
	ErrNotFound             = apperr.NotFound("notification.not_found")
	ErrAnnouncementNotFound = apperr.NotFound("announcement.not_found")
	ErrAnnouncementStale    = apperr.Conflict("announcement.stale_version")
	ErrAlreadyRetracted     = apperr.Conflict("announcement.retracted")
	ErrUnknownAudience      = apperr.Invalid("announcement.unknown_audience", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"notification.not_found", "announcement.not_found", "announcement.stale_version",
	"announcement.retracted", "announcement.unknown_audience"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// CheckTemplates is a start-up check: no template, in any language, uses a placeholder that
// could carry a mark, a balance or a health detail (BR-ACCESS-007).
func CheckTemplates(locales []string, lookup func(locale, key string) string) error {
	for _, l := range locales {
		for _, k := range TemplateKeys() {
			for _, p := range Placeholders(lookup(l, k)) {
				if slices.Contains(Unsafe, p) {
					return fmt.Errorf("notification: %s (%s) uses {%s}, which may not appear in a notification (BR-ACCESS-007)", k, l, p)
				}
			}
		}
	}
	return nil
}

// Audit actions this package writes.
const (
	AuditAnnounce audit.Action = "announcement.publish"
	AuditRetract  audit.Action = "announcement.retract"
)

const (
	EventAnnouncementPublished = "comms.AnnouncementPublished.v1"
	EventAnnouncementRetracted = "comms.AnnouncementRetracted.v1"
)

var EventTypes = []string{EventAnnouncementPublished, EventAnnouncementRetracted}
