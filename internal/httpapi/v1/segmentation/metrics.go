package segmentation

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
)

// Metrics are segmentation's own metrics (docs/observability.md, segmentation).
type Metrics struct {
	preview      *prometheus.HistogramVec
	ruleFailures *prometheus.CounterVec
	ingested     *prometheus.CounterVec
	rejected     *prometheus.CounterVec
	adjusted     *prometheus.CounterVec
	authFailures *prometheus.CounterVec
}

// NewMetrics registers the metrics.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		preview: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_segment_preview_duration_seconds", Help: "Preview (reach) duration.",
			Buckets: prometheus.ExponentialBuckets(0.005, 2, 12)}, []string{"outcome"}),
		ruleFailures: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_rule_validation_failures_total", Help: "Rule problems by code."}, []string{"code"}),
		ingested:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_events_ingested_total", Help: "Events and consent changes accepted."}, []string{"type"}),
		rejected:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_events_rejected_total", Help: "Events dropped or sent back for retry."}, []string{"reason"}),
		adjusted:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_event_adjustments_total", Help: "Events changed on intake."}, []string{"reason"}),
		authFailures: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_ingest_auth_failures_total", Help: "Intake requests refused."}, []string{"reason"}),
	}
	reg.MustRegister(m.preview, m.ruleFailures, m.ingested, m.rejected, m.adjusted, m.authFailures)
	return m
}

func (m *Metrics) intake(kind string, sum segmentation.Summary) {
	if m == nil {
		return
	}
	m.ingested.WithLabelValues(kind).Add(float64(sum.Stored))
	for _, r := range sum.Results {
		if r.Result != segmentation.OK {
			m.rejected.WithLabelValues(r.Reason).Inc()
		}
	}
	if sum.Clamped > 0 {
		m.adjusted.WithLabelValues("future_timestamp_clamp").Add(float64(sum.Clamped))
	}
}

func (m *Metrics) previewDone(start time.Time, outcome string) {
	if m != nil {
		m.preview.WithLabelValues(outcome).Observe(time.Since(start).Seconds())
	}
}

func (m *Metrics) rule(code string) {
	if m != nil {
		m.ruleFailures.WithLabelValues(code).Inc()
	}
}

func (m *Metrics) authFailed(reason string) {
	if m != nil {
		m.authFailures.WithLabelValues(reason).Inc()
	}
}
