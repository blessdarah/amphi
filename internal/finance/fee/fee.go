// Package fee is M17 Fees & billing (LLD M17 Fees and Holds) · first slice S-06.
package fee

import (
	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

// Invoice is the aggregate root. TODO(S-06).
type Invoice struct {
	ID        uuid.UUID
	StudentID uuid.UUID
	Total     money.XAF
	Paid      money.XAF
	Version   int
}

func (i Invoice) Balance() money.XAF { return i.Total.Sub(i.Paid) }
