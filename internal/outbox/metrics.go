package outbox

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Delivery outcomes, the outcome label of outbox_deliveries_total.
const (
	outcomeDelivered    = "delivered"
	outcomeRetried      = "retried"
	outcomeDeadLettered = "dead_lettered"
	outcomeReleased     = "released"
)

// metrics are the dispatcher's instruments. Labels are the event type and outcome only. The
// gauges are table-wide, so with several workers a dashboard takes their max, not their sum.
type metrics struct {
	deliveries *prometheus.CounterVec
	duration   *prometheus.HistogramVec
	oldest     prometheus.Gauge // the ADR-004 alert: above 30 s
	pending    prometheus.Gauge
	dead       prometheus.Gauge
}

// newMetrics registers on reg; nil keeps the instruments unregistered (tests).
func newMetrics(reg prometheus.Registerer) metrics {
	f := promauto.With(reg)
	return metrics{
		deliveries: f.NewCounterVec(prometheus.CounterOpts{Name: "outbox_deliveries_total",
			Help: "Delivery attempts by event type and outcome."}, []string{"event_type", "outcome"}),
		duration: f.NewHistogramVec(prometheus.HistogramOpts{Name: "outbox_delivery_duration_seconds",
			Help:    "Time to run an event's subscribers.",
			Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 20}}, []string{"event_type"}),
		oldest: f.NewGauge(prometheus.GaugeOpts{Name: "outbox_oldest_pending_seconds",
			Help: "Age of the oldest undelivered event, dead letters excluded."}),
		pending: f.NewGauge(prometheus.GaugeOpts{Name: "outbox_pending_events",
			Help: "Undelivered events, dead letters excluded."}),
		dead: f.NewGauge(prometheus.GaugeOpts{Name: "outbox_dead_lettered_events",
			Help: "Events parked after too many failures, waiting for someone."}),
	}
}

func (m metrics) outcome(eventType, outcome string) {
	m.deliveries.WithLabelValues(eventType, outcome).Inc()
}

func (m metrics) took(eventType string, d time.Duration) {
	m.duration.WithLabelValues(eventType).Observe(d.Seconds())
}

func (m metrics) backlog(l lagStats) {
	m.oldest.Set(l.oldest.Seconds())
	m.pending.Set(float64(l.pending))
	m.dead.Set(float64(l.dead))
}
