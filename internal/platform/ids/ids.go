// Package ids issues time-ordered UUIDv7 identifiers.
package ids

import "github.com/google/uuid"

type ID = uuid.UUID

// New returns a UUIDv7. It panics only if the system random source fails.
func New() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func Parse(s string) (uuid.UUID, error) { return uuid.Parse(s) }
