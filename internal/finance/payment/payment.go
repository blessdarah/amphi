// Package payment is M18 Payments (LLD M18 Payments, ADR-007).
package payment

import (
	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

type Status string

const (
	StatusInitiated Status = "initiated"
	StatusPending   Status = "pending"
	StatusConfirmed Status = "confirmed"
	StatusFailed    Status = "failed"
	StatusExpired   Status = "expired"
)

// Payment is the aggregate root. TODO(M18).
type Payment struct {
	ID        uuid.UUID
	StudentID uuid.UUID
	InvoiceID uuid.UUID
	Amount    money.XAF
	Status    Status
	Version   int
}
