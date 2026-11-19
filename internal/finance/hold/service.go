package hold

import (
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx    Tx
	Store Store
	Clock clock.Clock
}

// Service will hold the holds use cases (place, lift). TODO(M19): none yet; other modules read
// holds through Directory.
type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }
