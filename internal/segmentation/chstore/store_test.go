package chstore_test

import (
	"context"
	"log/slog"
	"net/url"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/chstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/ingest"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
)

var (
	cat     = catalog.New(catalog.Limits{MaxDepth: 3, MaxConditions: 20, MaxInValues: 100, MaxAmount: 365}, []string{"tr", "en"})
	asOf    = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	tenantA = tenant.Trusted(uuid.MustParse("0190f4a8-0000-7000-8000-00000000000a"))
	tenantB = tenant.Trusted(uuid.MustParse("0190f4a8-0000-7000-8000-00000000000b"))
)

func openStore(t *testing.T) *chstore.Store {
	t.Helper()
	ch := testinfra.StartClickHouse(t)
	ctx := context.Background()
	dsn := url.URL{Scheme: "clickhouse", User: url.UserPassword("scc_writer", "scc"), Host: ch.Addr, Path: "/scc"}
	if err := migrate.ClickHouse(ctx, dsn.String(), chstore.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	s, err := chstore.Open(ctx, chstore.Options{
		Addr: ch.Addr, Database: "scc", User: "scc_writer", Password: "scc", ReaderUser: "scc_reader", ReaderPassword: "scc",
		MaxExecutionTime: 5 * time.Second, MaxRowsToRead: 1_000_000, MaxMemoryUsage: "1GB", AsyncInsert: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mustRule(t *testing.T, s string) rule.Rule {
	t.Helper()
	r, problems := rule.Check([]byte(s), cat)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	return r
}

// seed writes the same data shape for a tenant: customer 1 and 2 in İstanbul with an open cart,
// customer 2 bought after the cart add, customer 3 in Ankara.
func seed(t *testing.T, s *chstore.Store, tn tenant.ID) {
	t.Helper()
	ctx := context.Background()
	customers := []ingest.Customer{
		{ID: 1, FirstName: "Ayşe", Email: "ayse@example.com", Phone: "+905550000001", City: "İstanbul", Language: "tr", Timezone: "Europe/Istanbul", SignupAt: asOf.AddDate(-1, 0, 0)},
		{ID: 2, FirstName: "Mehmet", Email: "", Phone: "+905550000002", City: "İstanbul", Language: "tr", Timezone: "Europe/Istanbul", SignupAt: asOf.AddDate(-1, 0, 0)},
		{ID: 3, FirstName: "John", Email: "john@example.com", City: "Ankara", Language: "en", Timezone: "Europe/Istanbul", SignupAt: asOf.AddDate(0, -1, 0)},
	}
	if err := s.UpsertCustomers(ctx, tn, customers, asOf); err != nil {
		t.Fatal(err)
	}
	cartAdd := func(c uint64, daysAgo int) ingest.Event {
		return ingest.Event{ID: uuid.New(), CustomerID: c, Type: "cart_add", OccurredAt: asOf.AddDate(0, 0, -daysAgo), Product: "Kulaklık", Price: 1299.9, Quantity: 1}
	}
	purchase := ingest.Event{ID: uuid.New(), CustomerID: 2, Type: "purchase", OccurredAt: asOf.AddDate(0, 0, -1), Price: 100, Quantity: 2}
	events := []ingest.Event{cartAdd(1, 5), cartAdd(2, 5), purchase, cartAdd(3, 40)}
	if err := s.WriteEvents(ctx, tn, events, ""); err != nil {
		t.Fatal(err)
	}
	// The same purchase again: totals must not double.
	if err := s.WriteEvents(ctx, tn, []ingest.Event{purchase}, ""); err != nil {
		t.Fatal(err)
	}
	consent := []ingest.ConsentChange{
		{ID: uuid.New(), CustomerID: 1, Channel: "sms", Granted: true, ChangedAt: asOf.AddDate(0, -2, 0)},
		{ID: uuid.New(), CustomerID: 1, Channel: "email", Granted: true, ChangedAt: asOf.AddDate(0, -2, 0)},
		{ID: uuid.New(), CustomerID: 2, Channel: "sms", Granted: true, ChangedAt: asOf.AddDate(0, -2, 0)},
		{ID: uuid.New(), CustomerID: 2, Channel: "sms", Granted: false, ChangedAt: asOf.AddDate(0, -1, 0)},
	}
	if err := s.WriteConsent(ctx, tn, consent, ""); err != nil {
		t.Fatal(err)
	}
}

func TestStore(t *testing.T) {
	s := openStore(t)
	seed(t, s, tenantA)
	ctx := context.Background()

	t.Run("reach follows the rule, consent and contact", func(t *testing.T) {
		r := mustRule(t, `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"istanbul"},{"field":"last_cart_add_at","operator":"within_last","value":{"amount":30,"unit":"day"}}]}`)
		reach, err := s.Reach(ctx, tenantA, r, asOf, 10)
		if err != nil {
			t.Fatal(err)
		}
		got := []int64{reach.Total, reach.SMS, reach.Email, reach.ByLanguage["tr"], int64(len(reach.Samples))}
		if diff := cmp.Diff([]int64{2, 1, 1, 2, 2}, got); diff != "" {
			t.Errorf("total, sms, email, tr, samples (-want +got):\n%s", diff)
		}
	})

	t.Run("cart_open and totals count a repeated purchase once", func(t *testing.T) {
		open, err := s.Reach(ctx, tenantA, mustRule(t, `{"op":"and","conditions":[{"field":"cart_open","operator":"eq","value":true}]}`), asOf, 0)
		if err != nil {
			t.Fatal(err)
		}
		orders, err := s.Reach(ctx, tenantA, mustRule(t, `{"op":"and","conditions":[{"field":"total_orders","operator":"eq","value":1},{"field":"total_spent","operator":"between","value":{"min":200,"max":200}}]}`), asOf, 0)
		if err != nil {
			t.Fatal(err)
		}
		if open.Total != 2 || orders.Total != 1 {
			t.Errorf("cart_open = %d (want 2), one order of 200 = %d (want 1)", open.Total, orders.Total)
		}
	})

	t.Run("another tenant sees nothing", func(t *testing.T) {
		reach, err := s.Reach(ctx, tenantB, mustRule(t, `{"op":"and","conditions":[{"field":"total_orders","operator":"gte","value":0}]}`), asOf, 10)
		if err != nil {
			t.Fatal(err)
		}
		if reach.Total != 0 || len(reach.Samples) != 0 {
			t.Errorf("tenant B reach = %+v, want nothing", reach)
		}
	})

	t.Run("snapshot pages in customer order and can be rebuilt", func(t *testing.T) {
		id := uuid.New()
		r := mustRule(t, `{"op":"and","conditions":[{"field":"total_orders","operator":"gte","value":0}]}`)
		for range 2 { // a rebuild must not mix with the first build
			counts, err := s.Build(ctx, tenantA, id, r, asOf)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(map[string]int64{"sms": 1, "email": 1}, counts); diff != "" {
				t.Errorf("counts (-want +got):\n%s", diff)
			}
		}
		first, err := s.Members(ctx, tenantA, id, "sms", 0, 2)
		if err != nil {
			t.Fatal(err)
		}
		second, err := s.Members(ctx, tenantA, id, "sms", first.Next, 2)
		if err != nil {
			t.Fatal(err)
		}
		var ids []uint64
		for _, m := range append(first.Members, second.Members...) {
			ids = append(ids, m.CustomerID)
		}
		if diff := cmp.Diff([]uint64{1, 2, 3}, ids); diff != "" || first.Done || !second.Done {
			t.Errorf("ids (-want +got):\n%s done=%v,%v", diff, first.Done, second.Done)
		}
		m := first.Members[0]
		if m.Contact != "+905550000001" || !m.Consent || m.Variables["first_name"] != "Ayşe" || m.Variables["last_cart_price"] != "1299.9" {
			t.Errorf("member 1 = %+v", m)
		}
		if first.Members[1].Consent {
			t.Error("customer 2 withdrew SMS consent but is reported with consent")
		}
		other, err := s.Members(ctx, tenantB, id, "sms", 0, 10)
		if err != nil || len(other.Members) != 0 {
			t.Errorf("tenant B read tenant A's snapshot: %+v, %v", other, err)
		}
	})
}
