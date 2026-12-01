package httpapi

import "github.com/prometheus/client_golang/prometheus"

// Metrics are the api's own metrics (docs/observability.md, api).
type Metrics struct {
	logins    *prometheus.CounterVec
	sse       prometheus.Gauge
	conflicts *prometheus.CounterVec
}

// NewMetrics registers the metrics.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		logins:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_auth_logins_total", Help: "Sign-in attempts."}, []string{"result"}),
		sse:       prometheus.NewGauge(prometheus.GaugeOpts{Name: "scc_sse_connections", Help: "Open server-sent event streams."}),
		conflicts: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_optimistic_lock_conflicts_total", Help: "Saves refused because someone else changed the row."}, []string{"entity"}),
	}
	reg.MustRegister(m.logins, m.sse, m.conflicts)
	return m
}
