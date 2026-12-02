package sender

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
)

// metrics implements service.Observer with Prometheus (docs/observability.md, sender).
type metrics struct {
	enqueued *prometheus.CounterVec
	attempts *prometheus.CounterVec
	final    *prometheus.CounterVec
	deferred *prometheus.CounterVec
	provider *prometheus.HistogramVec
	rateWait *prometheus.HistogramVec
}

func newMetrics(reg prometheus.Registerer) *metrics {
	m := &metrics{
		enqueued: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_messages_enqueued_total", Help: "Messages written at fan-out."}, []string{"channel"}),
		attempts: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_message_attempts_total", Help: "Provider calls by error class."}, []string{"channel", "result"}),
		final: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_messages_final_total", Help: "Messages that reached a final status."},
			[]string{"channel", "status", "reason"}),
		deferred: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_messages_deferred_total", Help: "Times a message waited without using an attempt."},
			[]string{"channel", "reason"}),
		provider: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_provider_request_duration_seconds", Help: "Provider call duration.",
			Buckets: prometheus.ExponentialBuckets(0.01, 2, 12)}, []string{"channel", "code_class"}),
		rateWait: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_ratelimit_wait_seconds", Help: "Waits imposed by the per-channel rate limit.",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 12)}, []string{"channel"}),
	}
	reg.MustRegister(m.enqueued, m.attempts, m.final, m.deferred, m.provider, m.rateWait)
	return m
}

func (m *metrics) Attempt(channel string, class sender.Class, status int, d time.Duration) {
	result := string(class)
	if status == 429 {
		result = "deferred"
	}
	m.attempts.WithLabelValues(channel, result).Inc()
	codeClass := "error"
	if status > 0 {
		codeClass = strconv.Itoa(status/100) + "xx"
	}
	m.provider.WithLabelValues(channel, codeClass).Observe(d.Seconds())
}

func (m *metrics) Final(channel, status, reason string) {
	m.final.WithLabelValues(channel, status, reason).Inc()
}

func (m *metrics) Deferred(channel, reason string, wait time.Duration) {
	m.deferred.WithLabelValues(channel, reason).Inc()
	if reason == "rate_limit" {
		m.rateWait.WithLabelValues(channel).Observe(wait.Seconds())
	}
}

// written counts messages written at fan-out; skipped ones are final already.
func (m *metrics) written(channel, status, reason string) {
	m.enqueued.WithLabelValues(channel).Inc()
	if status == sender.MessageSkipped {
		m.Final(channel, status, reason)
	}
}
