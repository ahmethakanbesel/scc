// Package seed fills the stack with synthetic data: two tenants, demo users, settings, and per tenant
// customers with events and consent (FEATURES.md, F16). Every value is generated; none is real.
package seed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	seg "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/segmentationapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Tenant is a seeded tenant.
type Tenant struct {
	ID   uuid.UUID
	Slug string
	Name string
}

// Tenants seeded in dev and test.
var Tenants = []Tenant{
	{ID: uuid.MustParse("0193a0c0-0000-7000-8000-00000000a001"), Slug: "acme-moda", Name: "Acme Moda"},
	{ID: uuid.MustParse("0193a0c0-0000-7000-8000-00000000b002"), Slug: "beta-market", Name: "Beta Market"},
}

type user struct {
	email, name, password, locale string
	roles                         map[string]membership // by tenant slug
}

type membership struct {
	role     string
	channels []string
}

// Run seeds the stack. When the tenants exist already it does nothing, so restarts are harmless.
func Run(ctx context.Context, cfg *Config, log *slog.Logger) error {
	tenants := Tenants[:min(max(cfg.Tenants, 1), len(Tenants))]
	conn, err := pgx.Connect(ctx, cfg.APIDatabaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()

	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenants WHERE slug = $1)`, tenants[0].Slug).Scan(&exists); err != nil {
		return err
	}
	if exists {
		log.InfoContext(ctx, "already seeded")
		return nil
	}

	seed := uint64(cfg.RandomSeed) //nolint:gosec // any value is a fine seed
	if cfg.RandomSeed == 0 {
		seed = uint64(time.Now().UnixNano()) //nolint:gosec,forbidigo // a random seed is the point
	}
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))

	users := []user{
		{email: cfg.AdminEmail, name: "Ayşe Kaya", password: cfg.AdminPassword, locale: "tr", roles: map[string]membership{
			"acme-moda": {"admin", []string{"sms", "email"}}, "beta-market": {"admin", []string{"sms", "email"}},
		}},
		{email: "marketer@example.com", name: "Mert Demir", password: "marketer", locale: "tr", roles: map[string]membership{
			"acme-moda": {"marketer", []string{"sms", "email"}}, "beta-market": {"marketer", []string{"email"}},
		}},
		{email: "viewer@example.com", name: "Emma Clark", password: "viewer", locale: "en", roles: map[string]membership{
			"acme-moda": {"viewer", []string{"sms", "email"}},
		}},
	}
	if err := seedAPI(ctx, conn, tenants, users, cfg.InternalAuthToken); err != nil {
		return fmt.Errorf("api data: %w", err)
	}
	log.InfoContext(ctx, "seeded tenants and users", "tenants", len(tenants), "users", len(users))

	signer := internaltoken.New(cfg.InternalAuthToken, 10*time.Minute, time.Now)
	client, err := seg.NewClientWithResponses(cfg.SegmentationURL,
		seg.WithHTTPClient(&http.Client{Timeout: 2 * time.Minute}),
		seg.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			t, err := tenant.From(ctx)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+signer.Sign(t, "seed"))
			return nil
		}))
	if err != nil {
		return err
	}
	now := time.Now().UTC() //nolint:forbidigo // seed data is relative to the moment it is made
	for i, tn := range tenants {
		tctx := tenant.With(ctx, tenant.Trusted(tn.ID))
		g := newGenerator(rng, now, uint64(i+1)*1_000_000) //nolint:gosec // small index
		if err := seedCustomers(tctx, client, g, cfg.Customers, cfg.EventsPerCustomer); err != nil {
			return fmt.Errorf("%s customers: %w", tn.Slug, err)
		}
		log.InfoContext(ctx, "seeded customers", "tenant", tn.Slug, "customers", cfg.Customers)
	}
	return nil
}

func seedAPI(ctx context.Context, conn *pgx.Conn, tenants []Tenant, users []user, internalSecret string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, t := range tenants {
		if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, slug, name) VALUES ($1, $2, $3)`, t.ID, t.Slug, t.Name); err != nil {
			return err
		}
		// Tenant-owned rows go through row-level security, even for the owner.
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, t.ID.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO settings (enabled_languages, fallback_language, timezone, quiet_hours_start, quiet_hours_end)
			VALUES ('{tr,en}', 'tr', 'Europe/Istanbul', '22:00', '09:00')`); err != nil {
			return err
		}
		// The simulator's key; derived from the internal secret, so dev and test only.
		id, key := ingestkey.Dev(internalSecret, t.Slug)
		_, secret, _ := ingestkey.Parse(key)
		if _, err := tx.Exec(ctx, `INSERT INTO ingest_keys (id, tenant_id, name, secret_hash) VALUES ($1, $2, 'Simulator (dev)', $3)`,
			id, t.ID, ingestkey.Hash(secret)); err != nil {
			return err
		}
	}
	for _, u := range users {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, email, name, password_hash, locale) VALUES ($1, $2, $3, $4, $5)`,
			id, u.email, u.name, auth.HashPassword(u.password), u.locale); err != nil {
			return err
		}
		for _, t := range tenants {
			m, ok := u.roles[t.Slug]
			if !ok {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO memberships (tenant_id, user_id, role, channels) VALUES ($1, $2, $3, $4)`,
				t.ID, id, m.role, m.channels); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

const batchSize = 5000

func seedCustomers(ctx context.Context, client *seg.ClientWithResponses, g *generator, n, eventsPer int) error {
	for start := 0; start < n; start += batchSize {
		end := min(start+batchSize, n)
		var customers []seg.CustomerProfile
		var events []seg.Event
		var consent []seg.ConsentChange
		for i := start; i < end; i++ {
			c, evs, cons := g.customer(uint64(i+1), eventsPer) //nolint:gosec // small index
			customers, events, consent = append(customers, c), append(events, evs...), append(consent, cons...)
		}
		resp, err := client.UpsertCustomersWithResponse(ctx, seg.UpsertCustomersJSONRequestBody{Customers: customers})
		if err != nil {
			return err
		}
		if resp.JSON200 == nil {
			return errors.New("customers: " + resp.Status() + " " + string(resp.Body))
		}
		for e := 0; e < len(events); e += batchSize {
			key := "seed-events-" + strconv.Itoa(start) + "-" + strconv.Itoa(e)
			r, err := client.IngestEventsWithResponse(ctx, &seg.IngestEventsParams{IdempotencyKey: &key},
				seg.IngestEventsJSONRequestBody{Events: events[e:min(e+batchSize, len(events))]})
			if err != nil {
				return err
			}
			if r.JSON200 == nil || r.JSON200.Retry > 0 {
				return errors.New("events: " + r.Status() + " " + string(r.Body))
			}
		}
		key := "seed-consent-" + strconv.Itoa(start)
		r, err := client.IngestConsentWithResponse(ctx, &seg.IngestConsentParams{IdempotencyKey: &key}, seg.IngestConsentJSONRequestBody{Changes: consent})
		if err != nil {
			return err
		}
		if r.JSON200 == nil || r.JSON200.Retry > 0 {
			return errors.New("consent: " + r.Status() + " " + string(r.Body))
		}
	}
	return nil
}
