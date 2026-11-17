package tenancy

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestForgetDropsOnlyThatTenant(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	r := NewResolver(nil, time.Minute)
	now := time.Now()
	r.byHost["a.localhost"] = cached{t: Tenant{ID: a}, at: now}
	r.byHost["a.example.cm"] = cached{t: Tenant{ID: a}, at: now}
	r.byHost["b.localhost"] = cached{t: Tenant{ID: b}, at: now}
	r.byHost["nope.localhost"] = cached{err: ErrUnknownTenant, at: now}

	r.Forget(a)
	if len(r.byHost) != 2 {
		t.Fatalf("left %v", r.byHost)
	}
	if _, ok := r.byHost["b.localhost"]; !ok {
		t.Fatal("other tenant forgotten")
	}
	if _, ok := r.byHost["nope.localhost"]; !ok {
		t.Fatal("unknown-host entry forgotten")
	}
}
