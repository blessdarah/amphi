package payment

import "github.com/google/uuid"

const EventConfirmed = "finance.PaymentConfirmed.v1"

var EventTypes = []string{EventConfirmed}

type Confirmed struct {
	PaymentID uuid.UUID `json:"paymentId"`
	StudentID uuid.UUID `json:"studentId"`
	InvoiceID uuid.UUID `json:"invoiceId"`
	Amount    int64     `json:"amount"`
}

func (Confirmed) EventType() string        { return EventConfirmed }
func (e Confirmed) AggregateID() uuid.UUID { return e.PaymentID }
