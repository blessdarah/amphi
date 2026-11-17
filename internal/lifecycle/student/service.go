package student

import (
	"unisys/internal/access"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx       Tx
	Store    Store
	Calendar Calendar
	Access   access.Authorizer
	Clock    clock.Clock
}

// Service holds the M06 use cases. TODO(M06): EnrolFromAdmission, GetMyProfile, UpdateMyContact, documents.
type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }
