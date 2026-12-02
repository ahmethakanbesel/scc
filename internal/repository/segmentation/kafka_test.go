package segmentation_test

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

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/segmentation"
)

func TestEventsGoToTheirLaneKeyedByCustomer(t *testing.T) {
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, repository.Topics...))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	w, err := repository.NewKafkaWriter(c.ListenAddrs(), nil, 5*time.Second, prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	tn := tenant.Trusted(uuid.New())
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	ev := segmentation.Event{ID: uuid.New(), CustomerID: 42, Type: "cart_add", OccurredAt: at, Product: "Kulaklık", Price: 1299.9, Quantity: 1}
	if err := w.WriteEvents(ctx, tn, []segmentation.Event{ev}, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteEvents(segmentation.WithLane(ctx, segmentation.Historical), tn, []segmentation.Event{ev}, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteConsent(ctx, tn, []segmentation.ConsentChange{{ID: uuid.New(), CustomerID: 42, Channel: "sms", ChangedAt: at}}, ""); err != nil {
		t.Fatal(err)
	}

	cl, err := kgo.NewClient(kgo.SeedBrokers(c.ListenAddrs()...), kgo.ConsumeTopics(repository.Topics...), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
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
	if err := json.Unmarshal(got[repository.EventsTopic].Value, &row); err != nil {
		t.Fatal(err)
	}
	if row["tenant_id"] != tn.String() || row["occurred_at"] != "2026-12-01 10:00:00.000" || row["price"] != "1299.90" {
		t.Errorf("event row = %v", row)
	}
	if !strings.Contains(string(got[repository.ConsentTopic].Value), `"channel":"sms"`) || got[repository.HistoricalTopic] == nil {
		t.Errorf("consent or historical record missing: %v", got)
	}
}
