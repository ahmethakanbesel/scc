// The Kafka writer appends accepted intake data to Kafka; ClickHouse consumes the topics with its
// Kafka table engine (DECISIONS.md, 37). Records are JSON rows in the ClickHouse tables' shape, keyed
// by tenant and customer so one customer's events keep their order.

package segmentation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Topics. The ClickHouse migration reads the same names.
const (
	EventsTopic     = "scc.events"
	HistoricalTopic = "scc.events.historical"
	ConsentTopic    = "scc.consent"
)

// Topics lists every topic intake writes.
var Topics = []string{EventsTopic, HistoricalTopic, ConsentTopic}

// Customers stores customer profiles; they go straight to ClickHouse.
type Customers interface {
	UpsertCustomers(ctx context.Context, t tenant.ID, customers []segmentation.Customer, now time.Time) error
}

// KafkaWriter produces intake data to Kafka.
type KafkaWriter struct {
	client    *kgo.Client
	customers Customers
	timeout   time.Duration
	duration  *prometheus.HistogramVec
	produced  *prometheus.CounterVec
}

// NewKafkaWriter connects to brokers. The producer is idempotent and waits for all in-sync replicas.
func NewKafkaWriter(brokers []string, customers Customers, timeout time.Duration, reg prometheus.Registerer) (*KafkaWriter, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerLinger(5*time.Millisecond),
		kgo.ProducerBatchCompression(kgo.ZstdCompression(), kgo.SnappyCompression(), kgo.NoCompression()),
		kgo.RecordPartitioner(kgo.StickyKeyPartitioner(nil)),
	)
	if err != nil {
		return nil, err
	}
	w := &KafkaWriter{
		client: cl, customers: customers, timeout: timeout,
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_kafka_produce_duration_seconds", Help: "Time until Kafka acknowledged a batch.",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 12)}, []string{"topic"}),
		produced: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_kafka_produced_total", Help: "Records produced to Kafka."}, []string{"topic", "result"}),
	}
	reg.MustRegister(w.duration, w.produced)
	return w, nil
}

// Ping is a readiness check.
func (w *KafkaWriter) Ping(ctx context.Context) error { return w.client.Ping(ctx) }

// Close flushes and closes the client.
func (w *KafkaWriter) Close() { w.client.Close() }

type eventRow struct {
	TenantID   string            `json:"tenant_id"`
	EventID    string            `json:"event_id"`
	CustomerID uint64            `json:"customer_id"`
	Type       string            `json:"type"`
	OccurredAt string            `json:"occurred_at"`
	Product    string            `json:"product"`
	Price      string            `json:"price"`
	Quantity   int               `json:"quantity"`
	Properties map[string]string `json:"properties"`
}

type consentRow struct {
	TenantID   string `json:"tenant_id"`
	CustomerID uint64 `json:"customer_id"`
	Channel    string `json:"channel"`
	Granted    bool   `json:"granted"`
	Source     string `json:"source"`
	ChangedAt  string `json:"changed_at"`
}

func key(t tenant.ID, customer uint64) []byte {
	return []byte(t.String() + ":" + strconv.FormatUint(customer, 10))
}

// WriteEvents appends events to the live or historical topic.
func (w *KafkaWriter) WriteEvents(ctx context.Context, t tenant.ID, events []segmentation.Event, _ string) error {
	topic := EventsTopic
	if segmentation.LaneFrom(ctx) == segmentation.Historical {
		topic = HistoricalTopic
	}
	recs := make([]*kgo.Record, len(events))
	for i, e := range events {
		props := e.Properties
		if props == nil {
			props = map[string]string{}
		}
		v, err := json.Marshal(eventRow{
			TenantID: t.String(), EventID: e.ID.String(), CustomerID: e.CustomerID, Type: e.Type,
			OccurredAt: e.OccurredAt.UTC().Format(timeFormat), Product: e.Product, Price: strconv.FormatFloat(e.Price, 'f', 2, 64),
			Quantity: min(max(e.Quantity, 0), 65535), Properties: props,
		})
		if err != nil {
			return err
		}
		recs[i] = &kgo.Record{Topic: topic, Key: key(t, e.CustomerID), Value: v}
	}
	return w.produce(ctx, topic, recs)
}

// WriteConsent appends consent changes.
func (w *KafkaWriter) WriteConsent(ctx context.Context, t tenant.ID, changes []segmentation.ConsentChange, _ string) error {
	recs := make([]*kgo.Record, len(changes))
	for i, c := range changes {
		v, err := json.Marshal(consentRow{
			TenantID: t.String(), CustomerID: c.CustomerID, Channel: c.Channel, Granted: c.Granted, Source: c.Source,
			ChangedAt: c.ChangedAt.UTC().Format(timeFormat),
		})
		if err != nil {
			return err
		}
		recs[i] = &kgo.Record{Topic: ConsentTopic, Key: key(t, c.CustomerID), Value: v}
	}
	return w.produce(ctx, ConsentTopic, recs)
}

// UpsertCustomers stores profiles directly in ClickHouse.
func (w *KafkaWriter) UpsertCustomers(ctx context.Context, t tenant.ID, customers []segmentation.Customer, now time.Time) error {
	return w.customers.UpsertCustomers(ctx, t, customers, now)
}

func (w *KafkaWriter) produce(ctx context.Context, topic string, recs []*kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	start := time.Now() //nolint:forbidigo // measuring a duration
	err := w.client.ProduceSync(ctx, recs...).FirstErr()
	w.duration.WithLabelValues(topic).Observe(time.Since(start).Seconds()) //nolint:forbidigo // measuring a duration
	result := "ok"
	if err != nil {
		result = "error"
	}
	w.produced.WithLabelValues(topic, result).Add(float64(len(recs)))
	if err != nil {
		return fmt.Errorf("produce to %s: %w", topic, err)
	}
	return nil
}

// EnsureTopics creates the intake topics when they don't exist.
func EnsureTopics(ctx context.Context, brokers []string, partitions int32) error {
	cl, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		return err
	}
	defer cl.Close()
	res, err := kadm.NewClient(cl).CreateTopics(ctx, partitions, -1, nil, Topics...)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range res.Sorted() {
		if r.Err != nil && !errors.Is(r.Err, kerr.TopicAlreadyExists) {
			errs = append(errs, fmt.Errorf("topic %s: %w", r.Topic, r.Err))
		}
	}
	return errors.Join(errs...)
}
