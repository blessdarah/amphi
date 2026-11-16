package payment

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

// Aggregator is the HTTP client for the payment aggregator. TODO(M18).
type Aggregator struct{}

func NewAggregator() *Aggregator { return &Aggregator{} }

var errAggregator = errors.New("payment aggregator: not implemented")

func (*Aggregator) Collect(context.Context, uuid.UUID, string, money.XAF) (string, error) {
	return "", errAggregator
}
func (*Aggregator) Status(context.Context, string) (Status, error) { return "", errAggregator }
