package registration

import (
	"unisys/internal/access"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx          Tx
	Store       Store
	Eligibility Eligibility
	Access      access.Authorizer
	Clock       clock.Clock
}

// Service holds the M07 use cases. Every write: access → gates → aggregate → store → outbox → audit, one Tx.
type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }
