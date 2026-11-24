package telemetry

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	poolConnsDesc = prometheus.NewDesc("db_client_connections", "Connections in the pool, by state.", []string{"pool", "state"}, nil)
	poolMaxDesc   = prometheus.NewDesc("db_client_connections_max", "The pool's maximum size.", []string{"pool"}, nil)
	poolWaitsDesc = prometheus.NewDesc("db_client_connection_waits_total",
		"Acquires that had to wait because no connection was free.", []string{"pool"}, nil)
)

// poolCollector reads each pool's statistics at scrape time.
type poolCollector map[string]*pgxpool.Pool

// ObservePools reports the pools' usage on reg. A nil pool is skipped (platform is optional).
func ObservePools(reg prometheus.Registerer, pools map[string]*pgxpool.Pool) error {
	return reg.Register(poolCollector(pools))
}

func (c poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- poolConnsDesc
	ch <- poolMaxDesc
	ch <- poolWaitsDesc
}

func (c poolCollector) Collect(ch chan<- prometheus.Metric) {
	for name, p := range c {
		if p == nil {
			continue
		}
		s := p.Stat()
		ch <- prometheus.MustNewConstMetric(poolConnsDesc, prometheus.GaugeValue, float64(s.AcquiredConns()), name, "used")
		ch <- prometheus.MustNewConstMetric(poolConnsDesc, prometheus.GaugeValue, float64(s.IdleConns()), name, "idle")
		ch <- prometheus.MustNewConstMetric(poolMaxDesc, prometheus.GaugeValue, float64(s.MaxConns()), name)
		ch <- prometheus.MustNewConstMetric(poolWaitsDesc, prometheus.CounterValue, float64(s.EmptyAcquireCount()), name)
	}
}
