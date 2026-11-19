package calendar

import (
	"context"
	"testing"
	"time"

	"unisys/internal/platform/clock"
	"unisys/internal/tenancy"
)

func TestTodayUsesTenantTimeZone(t *testing.T) {
	// 23:30 UTC on 15 Jan is already 16 Jan in Douala (UTC+1).
	s := NewDirectory(nil, clock.Fixed{T: time.Date(2027, 1, 15, 23, 30, 0, 0, time.UTC)})
	ctx := tenancy.With(context.Background(), tenancy.Tenant{TimeZone: clock.Douala})
	if got := s.Today(ctx); got.Day() != 16 {
		t.Fatalf("got %v", got)
	}
}
