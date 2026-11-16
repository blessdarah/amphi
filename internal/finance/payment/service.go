package payment

import (
	"unisys/internal/access"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx      Tx
	Store   Store
	Gateway Gateway
	Access  access.Authorizer
	Clock   clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }
