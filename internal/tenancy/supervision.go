package tenancy

import (
	"context"

	"github.com/google/uuid"
)

// Supervision lets a parent institution read an affiliated institute (NFR-TEN-02).
// AsSupervisor checks an active tenant_supervisions row and a supervisory role in
// the parent, then returns a read-only context scoped to the child tenant.
//
// TODO: implement with the first supervision use case.
type Supervision interface {
	AsSupervisor(ctx context.Context, child uuid.UUID, scope string) (context.Context, error)
}
