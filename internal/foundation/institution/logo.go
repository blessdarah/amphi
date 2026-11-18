package institution

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Logo is the school's logo (A-01 step 2): on transcripts, receipts and the portal. PNG, JPEG
// or WebP up to 1 MB. Not SVG: an SVG is a document that can carry script, and the logo is
// served from the school's own site.
type Logo struct {
	ContentType string
	FileName    string
	Bytes       []byte
	SHA256      []byte
	UpdatedAt   time.Time
	UpdatedBy   *uuid.UUID
}

// MaxLogoBytes is the largest logo accepted.
const MaxLogoBytes = 1 << 20

var (
	ErrNoLogo       = apperr.NotFound("institution.no_logo")
	ErrLogoTooLarge = apperr.Invalid("institution.logo_too_large", map[string]any{"maxBytes": MaxLogoBytes})
	ErrLogoType     = apperr.Invalid("institution.logo_type", map[string]any{"allowed": "PNG, JPEG, WebP"})
)

// Check works out the type from the file's first bytes (never the name or the browser's
// claim) and fills in the hash.
func (l Logo) Check() (Logo, error) {
	if len(l.Bytes) == 0 || len(l.Bytes) > MaxLogoBytes {
		return Logo{}, ErrLogoTooLarge
	}
	switch b := l.Bytes; {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		l.ContentType = "image/png"
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		l.ContentType = "image/jpeg"
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		l.ContentType = "image/webp"
	default:
		return Logo{}, ErrLogoType
	}
	l.FileName = strings.TrimSpace(l.FileName)
	if l.FileName == "" {
		l.FileName = "logo"
	}
	if r := []rune(l.FileName); len(r) > 200 {
		l.FileName = string(r[:200])
	}
	h := sha256.Sum256(l.Bytes)
	l.SHA256 = h[:]
	return l, nil
}
