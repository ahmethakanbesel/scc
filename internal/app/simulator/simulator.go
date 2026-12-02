// Package simulator produces customer activity for the demo: cart adds, purchases, page views and a
// few opt-outs, so segment counts change while you watch (FEATURES.md, F12). All data is synthetic.
package simulator

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/seed"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	seg "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/segmentationapi"
	snd "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/senderapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var products = []string{"Kablosuz Kulaklık", "Spor Ayakkabı", "Deri Ceket", "Akıllı Saat", "Sırt Çantası"}

// New builds the service's components.
func New(_ context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	signer := internaltoken.New(cfg.AuthToken, time.Minute, time.Now)
	editor := func(ctx context.Context, req *http.Request) error {
		t, err := tenant.From(ctx)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+signer.Sign(t, "simulator"))
		return nil
	}
	hc := &http.Client{Timeout: 10 * time.Second}
	// Intake uses each tenant's ingest key, like an outside system would (DECISIONS.md, 34).
	keys := map[string]string{}
	for _, t := range seed.Tenants {
		_, keys[t.ID.String()] = ingestkey.Dev(cfg.AuthToken, t.Slug)
	}
	keyEditor := func(ctx context.Context, req *http.Request) error {
		t, err := tenant.From(ctx)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+keys[t.String()])
		return nil
	}
	segc, err := seg.NewClientWithResponses(cfg.SegmentationURL, seg.WithHTTPClient(hc), seg.WithRequestEditorFn(keyEditor))
	if err != nil {
		return nil, err
	}
	sndc, err := snd.NewClientWithResponses(cfg.SenderURL, snd.WithHTTPClient(hc), snd.WithRequestEditorFn(editor))
	if err != nil {
		return nil, err
	}
	var tenants []seed.Tenant
	for _, t := range seed.Tenants {
		if strings.Contains(","+cfg.TenantSlugs+",", ","+t.Slug+",") {
			tenants = append(tenants, t)
		}
	}
	seedVal := uint64(cfg.RandomSeed) //nolint:gosec // any value is a fine seed
	if seedVal == 0 {
		seedVal = uint64(time.Now().UnixNano()) //nolint:gosec,forbidigo // random seed
	}
	rng := rand.New(rand.NewPCG(seedVal, seedVal^0xabcdef)) //nolint:gosec // simulation

	loop := func(ctx context.Context) error {
		if !cfg.Enabled {
			<-ctx.Done()
			return nil
		}
		perBatch := max(int(float64(cfg.EventsPerSecond)*cfg.BatchInterval.Seconds()), 1)
		tick := time.NewTicker(cfg.BatchInterval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
			for ti, tn := range tenants {
				tctx := tenant.With(ctx, tenant.Trusted(tn.ID))
				offset := uint64(ti+1) * 1_000_000 //nolint:gosec // small
				var events []seg.Event
				var optOuts []seg.ConsentChange
				var suppressions []snd.Suppression
				now := time.Now().UTC() //nolint:forbidigo // live simulation
				for range perBatch {
					id := offset + 1 + uint64(rng.IntN(max(cfg.Customers, 1))) //nolint:gosec // small
					p := products[rng.IntN(len(products))]
					price, qty := 500+float64(rng.IntN(4000)), 1
					typ := seg.EventType("page_view")
					switch r := rng.IntN(100); {
					case r < 40:
						typ = "cart_add"
					case r < 55:
						typ = "purchase"
					}
					events = append(events, seg.Event{EventId: uuid.New(), CustomerId: id, Type: typ, OccurredAt: now, Product: &p, Price: &price, Quantity: &qty})
					if rng.Float64() < cfg.OptOutRate {
						ch := []string{"sms", "email"}[rng.IntN(2)]
						src := "simulator"
						optOuts = append(optOuts, seg.ConsentChange{ChangeId: uuid.New(), CustomerId: id, Channel: seg.Channel(ch), Granted: false, Source: &src, ChangedAt: now})
						suppressions = append(suppressions, snd.Suppression{Channel: snd.Channel(ch), CustomerId: id, Reason: "opt_out"})
					}
				}
				if _, err := segc.IngestEventsWithResponse(tctx, &seg.IngestEventsParams{}, seg.IngestEventsJSONRequestBody{Events: events}); err != nil {
					env.Log.WarnContext(ctx, "events not sent", "tenant", tn.Slug, "error", err)
				}
				if len(optOuts) > 0 {
					if _, err := segc.IngestConsentWithResponse(tctx, &seg.IngestConsentParams{}, seg.IngestConsentJSONRequestBody{Changes: optOuts}); err != nil {
						env.Log.WarnContext(ctx, "opt-outs not sent", "tenant", tn.Slug, "error", err)
					}
					if _, err := sndc.SuppressWithResponse(tctx, snd.SuppressJSONRequestBody{Suppressions: suppressions}); err != nil {
						env.Log.WarnContext(ctx, "suppressions not sent", "tenant", tn.Slug, "error", err)
					}
				}
			}
		}
	}
	admin := httpx.NewServer(cfg.HTTPAddr, http.NotFoundHandler(), cfg.Server)
	return []run.Component{loop, func(ctx context.Context) error { return httpx.Serve(ctx, admin, cfg.ShutdownTimeout) }}, nil
}
