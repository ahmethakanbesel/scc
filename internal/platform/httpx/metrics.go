package httpx

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	uuidRe  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	digitRe = regexp.MustCompile(`^[0-9]+$`)
)

// Route turns a path into a low-cardinality label: ids, tenant slugs and tokens become placeholders
// (docs/observability.md, Metric rules).
func Route(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		switch {
		case uuidRe.MatchString(p), digitRe.MatchString(p):
			parts[i] = "{id}"
		case i > 0 && parts[i-1] == "t":
			parts[i] = "{tenant}"
		case i > 0 && parts[i-1] == "u":
			parts[i] = "{token}"
		case len(p) > 40:
			parts[i] = "{value}"
		}
	}
	if len(parts) > 8 {
		parts = append(parts[:8], "…")
	}
	return "/" + strings.Join(parts, "/")
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) { r.status = code; r.ResponseWriter.WriteHeader(code) }
func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Instrument counts requests and their duration by route, method and status code.
func Instrument(reg prometheus.Registerer, next http.Handler) http.Handler {
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_http_server_requests_total", Help: "HTTP requests served."}, []string{"route", "method", "code"})
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_http_server_request_duration_seconds", Help: "HTTP request duration.",
		Buckets: prometheus.ExponentialBuckets(0.005, 2, 12)}, []string{"route", "method"})
	reg.MustRegister(requests, duration)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now() //nolint:forbidigo // measuring a duration
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		route := Route(r.URL.Path)
		requests.WithLabelValues(route, r.Method, strconv.Itoa(rec.status)).Inc()
		duration.WithLabelValues(route, r.Method).Observe(time.Since(start).Seconds())
	})
}

// ClientMetrics counts calls to other services.
type ClientMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// NewClientMetrics registers the client metrics once per process.
func NewClientMetrics(reg prometheus.Registerer) *ClientMetrics {
	m := &ClientMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_http_client_requests_total", Help: "Calls to other services."}, []string{"target", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_http_client_request_duration_seconds", Help: "Duration of calls to other services.",
			Buckets: prometheus.ExponentialBuckets(0.005, 2, 12)}, []string{"target"}),
	}
	reg.MustRegister(m.requests, m.duration)
	return m
}

type roundTripper struct {
	m      *ClientMetrics
	target string
	next   http.RoundTripper
}

func (t roundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	start := time.Now() //nolint:forbidigo // measuring a duration
	resp, err := t.next.RoundTrip(r)
	code := "error"
	if err == nil {
		code = strconv.Itoa(resp.StatusCode)
	}
	t.m.requests.WithLabelValues(t.target, code).Inc()
	t.m.duration.WithLabelValues(t.target).Observe(time.Since(start).Seconds())
	return resp, err
}

// Client returns an HTTP client for target whose calls are counted. m may be nil.
func (m *ClientMetrics) Client(target string, timeout time.Duration) *http.Client {
	if m == nil {
		return &http.Client{Timeout: timeout}
	}
	return &http.Client{Timeout: timeout, Transport: roundTripper{m: m, target: target, next: http.DefaultTransport}}
}
