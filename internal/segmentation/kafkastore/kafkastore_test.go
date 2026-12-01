package kafkastore_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/ingest"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/kafkastore"
)

func TestEventsGoToTheirLaneKeyedByCustomer(t *testing.T) {
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, kafkastore.Topics...))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	w, err := kafkastore.New(c.ListenAddrs(), nil, 5*time.Second, prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	tn := tenant.Trusted(uuid.New())
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	ev := ingest.Event{ID: uuid.New(), CustomerID: 42, Type: "cart_add", OccurredAt: at, Product: "Kulaklık", Price: 1299.9, Quantity: 1}
	if err := w.WriteEvents(ctx, tn, []ingest.Event{ev}, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteEvents(ingest.WithLane(ctx, ingest.Historical), tn, []ingest.Event{ev}, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteConsent(ctx, tn, []ingest.ConsentChange{{ID: uuid.New(), CustomerID: 42, Channel: "sms", ChangedAt: at}}, ""); err != nil {
		t.Fatal(err)
	}

	cl, err := kgo.NewClient(kgo.SeedBrokers(c.ListenAddrs()...), kgo.ConsumeTopics(kafkastore.Topics...), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	got := map[string]*kgo.Record{}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for len(got) < 3 {
		fs := cl.PollFetches(pctx)
		if pctx.Err() != nil {
			t.Fatalf("only %d of 3 records arrived", len(got))
		}
		fs.EachRecord(func(r *kgo.Record) { got[r.Topic] = r })
	}
	for topic, r := range got {
		if string(r.Key) != tn.String()+":42" {
			t.Errorf("%s: key %q", topic, r.Key)
		}
	}
	var row map[string]any
	if err := json.Unmarshal(got[kafkastore.EventsTopic].Value, &row); err != nil {
		t.Fatal(err)
	}
	if row["tenant_id"] != tn.String() || row["occurred_at"] != "2026-12-01 10:00:00.000" || row["price"] != "1299.90" {
		t.Errorf("event row = %v", row)
	}
	if !strings.Contains(string(got[kafkastore.ConsentTopic].Value), `"channel":"sms"`) || got[kafkastore.HistoricalTopic] == nil {
		t.Errorf("consent or historical record missing: %v", got)
	}
}
