package outbox

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"unisys/internal/platform/clock"
)

func TestRetryDelay(t *testing.T) {
	for attempt, want := range map[int]time.Duration{0: 2 * time.Second, 1: 2 * time.Second, 2: 4 * time.Second,
		5: 32 * time.Second, 9: 512 * time.Second, 10: maxBackoff, 60: maxBackoff} {
		if got := retryDelay(attempt); got != want {
			t.Errorf("attempt %d: %v, want %v", attempt, got, want)
		}
	}
}

type fakeStore struct {
	mu       sync.Mutex
	batch    []claimed
	done     []uuid.UUID
	released []uuid.UUID
	failedAt time.Time
	dead     bool
	msg      string
}

func (s *fakeStore) claim(context.Context, time.Time, time.Time, int, *uuid.UUID) ([]claimed, error) {
	b := s.batch
	s.batch = nil
	return b, nil
}
func (s *fakeStore) delivered(_ context.Context, e claimed, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = append(s.done, e.ID)
	return nil
}
func (s *fakeStore) failed(_ context.Context, _ claimed, at time.Time, dead bool, msg string) error {
	s.failedAt, s.dead, s.msg = at, dead, msg
	return nil
}
func (s *fakeStore) release(_ context.Context, e claimed, _ time.Time) error {
	s.released = append(s.released, e.ID)
	return nil
}
func (s *fakeStore) lag(context.Context, time.Time) (lagStats, error) { return lagStats{}, nil }

type deliverFunc func(context.Context, Envelope) error

func (f deliverFunc) Deliver(ctx context.Context, e Envelope) error { return f(ctx, e) }

var t0 = time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

func rig(s *fakeStore, f deliverFunc) *Dispatcher {
	return &Dispatcher{store: s, deliver: f, m: newMetrics(nil), o: Options{MaxAttempts: 3, Clock: clock.Fixed{T: t0}}.withDefaults()}
}

func event(attempts int, lease time.Duration) claimed {
	return claimed{Envelope: Envelope{ID: uuid.New()}, Attempts: attempts, LeaseUntil: t0.Add(lease)}
}

func TestProcessOutcomes(t *testing.T) {
	ok := func(context.Context, Envelope) error { return nil }
	boom := func(context.Context, Envelope) error { return errors.New("boom") }

	s := &fakeStore{}
	e := event(1, time.Minute)
	rig(s, ok).process(context.Background(), e)
	if len(s.done) != 1 || s.done[0] != e.ID {
		t.Fatalf("delivered: %+v", s)
	}

	s = &fakeStore{}
	rig(s, boom).process(context.Background(), event(2, time.Minute))
	if s.dead || !s.failedAt.Equal(t0.Add(4*time.Second)) || s.msg != "boom" {
		t.Fatalf("retry: %+v", s)
	}

	s = &fakeStore{}
	rig(s, boom).process(context.Background(), event(3, time.Minute))
	if !s.dead {
		t.Fatalf("last attempt must dead-letter: %+v", s)
	}
}

func TestProcessReleasesWithoutPenalty(t *testing.T) {
	ran := false
	run := func(context.Context, Envelope) error { ran = true; return nil }

	// Too little lease left to finish safely.
	s := &fakeStore{}
	rig(s, run).process(context.Background(), event(1, time.Second))
	if ran || len(s.released) != 1 {
		t.Fatalf("short lease: ran %v, %+v", ran, s)
	}

	// Already stopping.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s = &fakeStore{}
	rig(s, run).process(ctx, event(1, time.Minute))
	if ran || len(s.released) != 1 {
		t.Fatalf("stopped: ran %v, %+v", ran, s)
	}

	// Stopped during delivery: the handler's error isn't the event's fault.
	ctx, cancel = context.WithCancel(context.Background())
	s = &fakeStore{}
	rig(s, func(context.Context, Envelope) error { cancel(); return context.Canceled }).process(ctx, event(3, time.Minute))
	if s.dead || len(s.released) != 1 {
		t.Fatalf("stopped mid-delivery: %+v", s)
	}
}

func TestRunOnceCountsAndDeliversBatch(t *testing.T) {
	s := &fakeStore{batch: []claimed{event(1, time.Minute), event(1, time.Minute), event(1, time.Minute)}}
	d := rig(s, func(context.Context, Envelope) error { return nil })
	if n, err := d.RunOnce(context.Background()); err != nil || n != 3 || len(s.done) != 3 {
		t.Fatalf("%d %v %d", n, err, len(s.done))
	}
}

func TestCallRecoversPanic(t *testing.T) {
	err := call(context.Background(), func(context.Context, Envelope) error { panic("nope") }, Envelope{})
	if err == nil || err.Error() != "handler panicked: nope" {
		t.Fatalf("%v", err)
	}
}

func TestDeliveryMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	s := &fakeStore{}
	d := rig(s, func(_ context.Context, e Envelope) error {
		if e.Type == "test.Bad.v1" {
			return errors.New("boom")
		}
		return nil
	})
	d.m = newMetrics(reg)
	ev := func(typ string, attempts int) claimed {
		e := event(attempts, time.Minute)
		e.Type = typ
		return e
	}
	ctx := context.Background()
	d.process(ctx, ev("test.Good.v1", 1))
	d.process(ctx, ev("test.Bad.v1", 1))
	d.process(ctx, ev("test.Bad.v1", 3))
	d.process(ctx, ev("test.Good.v1", 1))
	d.m.backlog(lagStats{oldest: 42 * time.Second, pending: 7, dead: 2})

	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	out := rec.Body.String()
	for _, want := range []string{
		`outbox_deliveries_total{event_type="test.Good.v1",outcome="delivered"} 2`,
		`outbox_deliveries_total{event_type="test.Bad.v1",outcome="retried"} 1`,
		`outbox_deliveries_total{event_type="test.Bad.v1",outcome="dead_lettered"} 1`,
		`outbox_delivery_duration_seconds_count{event_type="test.Good.v1"} 2`,
		"outbox_oldest_pending_seconds 42",
		"outbox_pending_events 7",
		"outbox_dead_lettered_events 2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
}
