// Package breaker keeps circuit breakers per name (provider and channel). Each process runs a local
// sony/gobreaker breaker; the open state is shared through Valkey so every process stops together,
// and only one process sends the half-open test requests (DECISIONS.md, 16). Without Valkey the local
// breakers still work. Admins can force a breaker open or closed.
package breaker

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"github.com/sony/gobreaker/v2"
)

// Modes.
const (
	Auto   = "auto"
	Open   = "open"
	Closed = "closed"
)

// Settings configure every breaker.
type Settings struct {
	ConsecutiveFailures uint32
	FailureRatio        float64
	MinRequests         uint32
	OpenTimeout         time.Duration
	HalfOpenRequests    uint32
	Shared              bool
	StateTTL            time.Duration
	LockTTL             time.Duration
}

var errFailed = errors.New("call failed")

// Set holds the breakers.
type Set struct {
	settings Settings
	rdb      *redis.Client // nil: local only
	now      func() time.Time
	onChange func(name, from, to string)

	mu       sync.Mutex
	breakers map[string]*gobreaker.CircuitBreaker[struct{}]
	cache    map[string]cached

	transitions *prometheus.CounterVec
	storeErrors prometheus.Counter
}

type cached struct {
	openUntil time.Time
	mode      string
	at        time.Time
}

// New returns a set for names. rdb may be nil. onChange may be nil.
func New(names []string, s Settings, rdb *redis.Client, now func() time.Time, onChange func(name, from, to string)) *Set {
	if !s.Shared {
		rdb = nil
	}
	set := &Set{settings: s, rdb: rdb, now: now, onChange: onChange, breakers: map[string]*gobreaker.CircuitBreaker[struct{}]{}, cache: map[string]cached{},
		transitions: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_circuit_breaker_transitions_total", Help: "Breaker state changes."}, []string{"breaker", "to"}),
		storeErrors: prometheus.NewCounter(prometheus.CounterOpts{Name: "scc_circuit_breaker_store_errors_total", Help: "Failed reads of the shared breaker state; the local breaker is used."}),
	}
	for _, name := range names {
		set.breakers[name] = gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
			Name:        name,
			MaxRequests: s.HalfOpenRequests,
			Timeout:     s.OpenTimeout,
			ReadyToTrip: func(c gobreaker.Counts) bool {
				return c.ConsecutiveFailures >= s.ConsecutiveFailures ||
					(c.Requests >= s.MinRequests && float64(c.TotalFailures)/float64(c.Requests) >= s.FailureRatio)
			},
			OnStateChange: func(name string, from, to gobreaker.State) { set.changed(name, from, to) },
		})
	}
	return set
}

func (s *Set) key(name, part string) string { return "scc:breaker:" + name + ":" + part }

func (s *Set) changed(name string, from, to gobreaker.State) { //nolint:contextcheck // gobreaker calls this without a context
	if to == gobreaker.StateOpen && s.rdb != nil {
		ctx, cancel := context.WithTimeout(context.Background(), s.settings.LockTTL)
		defer cancel()
		until := s.now().Add(s.settings.OpenTimeout)
		_ = s.rdb.Set(ctx, s.key(name, "open_until"), until.UnixMilli(), s.settings.OpenTimeout).Err() // best effort
	}
	s.transitions.WithLabelValues(name, strings.ReplaceAll(to.String(), "-", "_")).Inc()
	if s.onChange != nil {
		s.onChange(name, from.String(), to.String())
	}
}

// shared reads the shared open time and mode, cached briefly.
func (s *Set) shared(ctx context.Context, name string) cached {
	now := s.now()
	s.mu.Lock()
	c, ok := s.cache[name]
	s.mu.Unlock()
	if ok && now.Sub(c.at) < 250*time.Millisecond {
		return c
	}
	c = cached{mode: Auto, at: now}
	if s.rdb != nil {
		ctx, cancel := context.WithTimeout(ctx, s.settings.LockTTL)
		defer cancel()
		vals, err := s.rdb.MGet(ctx, s.key(name, "open_until"), s.key(name, "mode")).Result()
		if err != nil {
			s.storeErrors.Inc()
		}
		if err == nil {
			if v, ok := vals[0].(string); ok {
				if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
					c.openUntil = time.UnixMilli(ms)
				}
			}
			if v, ok := vals[1].(string); ok && (v == Open || v == Closed) {
				c.mode = v
			}
		}
	}
	s.mu.Lock()
	s.cache[name] = c
	s.mu.Unlock()
	return c
}

// OpenFor returns how long calls for name should wait, or 0.
func (s *Set) OpenFor(ctx context.Context, name string) time.Duration {
	sh := s.shared(ctx, name)
	switch sh.mode {
	case Open:
		return 5 * time.Second
	case Closed:
		return 0
	}
	if wait := sh.openUntil.Sub(s.now()); wait > 0 {
		return wait
	}
	if b, ok := s.breakers[name]; ok && b.State() == gobreaker.StateOpen {
		return s.settings.OpenTimeout
	}
	return 0
}

// Execute runs call through the breaker; call reports whether it failed in a way that counts. open
// is true when the breaker refused the call.
func (s *Set) Execute(ctx context.Context, name string, call func() (failed bool)) (open bool) {
	sh := s.shared(ctx, name)
	switch {
	case sh.mode == Closed:
		call()
		return false
	case sh.mode == Open, sh.openUntil.After(s.now()):
		return true
	}
	b, ok := s.breakers[name]
	if !ok {
		call()
		return false
	}
	if b.State() == gobreaker.StateHalfOpen && !s.probe(ctx, name) {
		return true // another process is testing the provider
	}
	_, err := b.Execute(func() (struct{}, error) {
		if call() {
			return struct{}{}, errFailed
		}
		return struct{}{}, nil
	})
	return errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests)
}

// probe takes the shared right to send test requests while half-open.
func (s *Set) probe(ctx context.Context, name string) bool {
	if s.rdb == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, s.settings.LockTTL)
	defer cancel()
	ok, err := s.rdb.SetNX(ctx, s.key(name, "probe"), "1", s.settings.OpenTimeout).Result()
	return err != nil || ok // without Valkey, every process may probe
}

// State describes a breaker for the dashboard.
type State struct {
	Name      string
	State     string // closed, open, half_open
	Mode      string
	OpenUntil time.Time
}

// States lists every breaker.
func (s *Set) States(ctx context.Context) []State {
	out := make([]State, 0, len(s.breakers))
	for name, b := range s.breakers {
		sh := s.shared(ctx, name)
		st := State{Name: name, Mode: sh.mode, State: "closed"}
		switch {
		case sh.mode == Open, sh.openUntil.After(s.now()):
			st.State, st.OpenUntil = "open", sh.openUntil
		case b.State() == gobreaker.StateOpen:
			st.State = "open"
		case b.State() == gobreaker.StateHalfOpen:
			st.State = "half_open"
		}
		out = append(out, st)
	}
	return out
}

// ErrNoStore is returned when forcing a mode without Valkey.
var ErrNoStore = errors.New("breaker modes need Valkey")

// SetMode forces a breaker open or closed, or returns it to automatic.
func (s *Set) SetMode(ctx context.Context, name, mode string) error {
	if s.rdb == nil {
		return ErrNoStore
	}
	var err error
	if mode == Auto {
		err = s.rdb.Del(ctx, s.key(name, "mode"), s.key(name, "open_until")).Err()
	} else {
		err = s.rdb.Set(ctx, s.key(name, "mode"), mode, s.settings.StateTTL).Err()
	}
	s.mu.Lock()
	delete(s.cache, name)
	s.mu.Unlock()
	return err
}

var (
	stateDesc  = prometheus.NewDesc("scc_circuit_breaker_state", "Breaker state: 0 closed, 1 half-open, 2 open.", []string{"breaker"}, nil)
	forcedDesc = prometheus.NewDesc("scc_circuit_breaker_forced", "1 when an admin forced the breaker into mode.", []string{"breaker", "mode"}, nil)
)

// Register adds the breaker metrics to reg.
func (s *Set) Register(reg prometheus.Registerer) {
	reg.MustRegister(s.transitions, s.storeErrors, collector{s})
}

type collector struct{ s *Set }

func (collector) Describe(ch chan<- *prometheus.Desc) { ch <- stateDesc; ch <- forcedDesc }

func (c collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, st := range c.s.States(ctx) {
		v := map[string]float64{"closed": 0, "half_open": 1, "open": 2}[st.State]
		ch <- prometheus.MustNewConstMetric(stateDesc, prometheus.GaugeValue, v, st.Name)
		for _, mode := range []string{Open, Closed} {
			forced := 0.0
			if st.Mode == mode {
				forced = 1
			}
			ch <- prometheus.MustNewConstMetric(forcedDesc, prometheus.GaugeValue, forced, st.Name, mode)
		}
	}
}
