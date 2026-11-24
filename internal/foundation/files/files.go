// Package files is the private file store's records (ADR-011): an upload slot, a presigned PUT
// straight to the object store, a confirmation that checks what arrived, and short-lived
// presigned GETs. The domain links to a file id, never to a path.
//
// Virus scanning isn't built. A confirmed file stays "uploaded" and can't be used, except where
// Deps.TrustUploads is set: local and test environments only.
package files

import (
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusRequested Status = "requested"
	StatusUploaded  Status = "uploaded"
	StatusClean     Status = "clean"
	StatusInfected  Status = "infected"
	StatusAbandoned Status = "abandoned"
)

// Purposes and the limit on each. Documents and evidence share the ADR's 5 MB.
const (
	PurposeDocument = "document"
	PurposeEvidence = "evidence"
	MaxBytes        = 5 << 20
	UploadWindow    = 15 * time.Minute
	ReadWindow      = 5 * time.Minute
)

var contentTypes = []string{"application/pdf", "image/jpeg", "image/png"}

var (
	ErrNotFound     = apperr.NotFound("file.not_found")
	ErrNotUploaded  = apperr.Conflict("file.not_uploaded")
	ErrTooLarge     = apperr.Invalid("file.too_large", map[string]any{"maxBytes": MaxBytes})
	ErrWrongType    = apperr.Invalid("file.wrong_type", nil)
	ErrNotClean     = apperr.Conflict("file.not_clean")
	ErrNotOwner     = &apperr.Error{Code: "file.not_owner", Status: 403}
	ErrUnavailable  = &apperr.Error{Code: "file.storage_unavailable", Status: 502}
	ErrWrongState   = apperr.Conflict("file.wrong_state")
	ErrSizeMismatch = apperr.Invalid("file.size_mismatch", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"file.not_found", "file.not_uploaded", "file.too_large", "file.wrong_type", "file.not_clean",
	"file.not_owner", "file.storage_unavailable", "file.wrong_state", "file.size_mismatch"}

type File struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	Purpose     string
	ObjectKey   string
	FileName    string
	ContentType string
	Size        int64
	Status      Status
	CreatedAt   time.Time
	UploadedAt  *time.Time
}

// New is an upload slot. The key is built here: nothing the client sends becomes part of it.
func New(id, tenant, owner uuid.UUID, purpose, name, contentType string, size int64, now time.Time) (File, error) {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, `\`, "/")))
	switch {
	case purpose != PurposeDocument && purpose != PurposeEvidence:
		return File{}, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "purpose", "rule": "document or evidence"})
	case name == "" || name == "." || name == "/" || len(name) > 200:
		return File{}, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "fileName", "rule": "1-200 characters"})
	case !slices.Contains(contentTypes, contentType):
		return File{}, ErrWrongType
	case size <= 0 || size > MaxBytes:
		return File{}, ErrTooLarge
	}
	return File{ID: id, OwnerID: owner, Purpose: purpose, ObjectKey: tenant.String() + "/" + purpose + "/" + owner.String() + "/" + id.String(),
		FileName: name, ContentType: contentType, Size: size, Status: StatusRequested, CreatedAt: now}, nil
}

// Confirm checks what actually arrived against the slot. trusted marks it clean straight away.
func (f *File) Confirm(size int64, sniffed string, trusted bool, now time.Time) error {
	if f.Status != StatusRequested {
		return ErrWrongState
	}
	switch {
	case size > MaxBytes:
		return ErrTooLarge
	case size != f.Size:
		return ErrSizeMismatch
	case sniffed != f.ContentType:
		return ErrWrongType
	}
	f.Status, f.UploadedAt = StatusUploaded, &now
	if trusted {
		f.Status = StatusClean
	}
	return nil
}
