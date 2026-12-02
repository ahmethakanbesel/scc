package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/campaign"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/campaign"
)

// dispatcher answers the handover with a fixed result and counts calls.
type dispatcher struct {
	id    uuid.UUID
	err   error
	calls atomic.Int32
}

func (d *dispatcher) Dispatch(context.Context, tenant.ID, *campaign.Campaign) (uuid.UUID, error) {
	d.calls.Add(1)
	return d.id, d.err
}

type failingEnqueuer struct{}

func (failingEnqueuer) InsertTx(context.Context, pg.Tx, jobs.Args, jobs.Opts) error {
	return errors.New("queue unavailable")
}

type handoverEnv struct {
	db     *pg.DB
	owner  *pgx.Conn
	runner *jobs.Runner
	t      tenant.ID
	actor  campaign.Actor
}

func startHandoverEnv(t *testing.T) handoverEnv {
	t.Helper()
	ctx := context.Background()
	p := testinfra.StartPostgres(t)
	log := slog.New(slog.DiscardHandler)
	if err := migrate.Postgres(ctx, p.OwnerURL("api"), schema.Migrations(), log); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Migrate(ctx, p.OwnerURL("api"), "scc_app", log); err != nil {
		t.Fatal(err)
	}
	owner, err := pgx.Connect(ctx, p.OwnerURL("api"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(ctx) })
	tid, user := uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO tenants (id, slug, name) VALUES ($1, 'tenant-a', 'A')`, []any{tid}},
		{`INSERT INTO users (id, email, name, password_hash) VALUES ($1, 'a@example.com', 'A', 'x')`, []any{user}},
		{`INSERT INTO memberships (tenant_id, user_id, role, channels) VALUES ($1, $2, 'admin', '{sms}')`, []any{tid, user}},
	} {
		if _, err := owner.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	db, err := pg.Open(ctx, p.AppURL("api"), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	runner, err := jobs.New(ctx, p.AppURL("api"), 4, jobs.Config{
		Queues: map[string]int{campaign.HandoverQueue: 1}, MaxAttempts: 3, Backoff: func(int) time.Duration { return 10 * time.Millisecond }, Logger: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	return handoverEnv{db: db, owner: owner, runner: runner, t: tenant.Trusted(tid),
		actor: campaign.Actor{UserID: user, Membership: auth.Membership{TenantID: tid, Role: auth.Admin, Channels: []string{"sms"}}}}
}

// approved stores an approved campaign and returns it.
func (e handoverEnv) approved(ctx context.Context, t *testing.T, store *repository.Store) *campaign.Campaign {
	t.Helper()
	now := time.Now()
	c := campaign.New(uuid.New(), "brief", []string{"tr"}, e.actor.UserID, now)
	if err := c.SetPlan(composer.Plan{Name: "A", Segment: json.RawMessage(`{"op":"and","conditions":[]}`), Channels: []string{"sms"},
		Variants: []composer.Variant{{Key: "A", Weight: 100}}}, now); err != nil {
		t.Fatal(err)
	}
	if err := c.SetPiece(campaign.Key{Channel: "sms", Language: "tr", Variant: "A"}, map[string]string{"text": "x"}, nil, campaign.FromLLM, now); err != nil {
		t.Fatal(err)
	}
	if err := c.Approve(e.actor.UserID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, e.t, c, 0); err != nil {
		t.Fatal(err)
	}
	return c
}

func (e handoverEnv) service(store service.Store, d service.Dispatcher) *service.Service {
	return service.NewService(store, nil, nil, d, repository.NewAuditStore(e.db, slog.New(slog.DiscardHandler)), 1, time.Now)
}

func (e handoverEnv) handoverJobs(ctx context.Context, t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'campaign_handover' AND args->>'campaign' = $1`,
		id.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLaunchCommitsWithItsHandoverJob: launch and the job commit together or not at all, and a running
// runner hands the campaign over (DECISIONS.md, 39).
func TestLaunchCommitsWithItsHandoverJob(t *testing.T) {
	ctx := context.Background()
	e := startHandoverEnv(t)

	t.Run("queue failure keeps the campaign approved", func(t *testing.T) {
		store := repository.NewStore(e.db, failingEnqueuer{})
		c := e.approved(ctx, t, store)
		if _, err := e.service(store, &dispatcher{}).Launch(ctx, e.t, e.actor, c.ID(), c.Version()); err == nil {
			t.Fatal("launch succeeded without its handover job")
		}
		got, err := store.Get(ctx, e.t, c.ID())
		if err != nil || got.Status() != campaign.Approved {
			t.Errorf("status %s, %v; want approved", got.Status(), err)
		}
	})

	t.Run("runner hands the campaign over", func(t *testing.T) {
		store := repository.NewStore(e.db, e.runner)
		d := &dispatcher{id: uuid.New()}
		svc := e.service(store, d)
		jobs.Register(e.runner, func(ctx context.Context, j jobs.Job[campaign.HandoverJob]) error {
			tt := tenant.Trusted(j.Args.Tenant)
			return svc.HandOver(tenant.With(ctx, tt), tt, j.Args.Campaign, j.LastAttempt())
		})
		c := e.approved(ctx, t, store)
		launched, err := svc.Launch(ctx, e.t, e.actor, c.ID(), c.Version())
		if err != nil {
			t.Fatal(err)
		}
		if !launched.HandingOver() || e.handoverJobs(ctx, t, c.ID()) != 1 {
			t.Fatalf("handing over %v, jobs %d; want true and 1", launched.HandingOver(), e.handoverJobs(ctx, t, c.ID()))
		}
		runCtx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- e.runner.Run(runCtx) }()
		defer func() {
			stop()
			if err := <-done; err != nil {
				t.Errorf("runner: %v", err)
			}
		}()
		deadline := time.Now().Add(10 * time.Second)
		for {
			got, err := store.Get(ctx, e.t, c.ID())
			if err == nil && got.DispatchID() != nil {
				if *got.DispatchID() != d.id || d.calls.Load() != 1 {
					t.Errorf("dispatch %v after %d calls; want %v after 1", *got.DispatchID(), d.calls.Load(), d.id)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the campaign was not handed over")
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

func TestHandOver(t *testing.T) {
	ctx := context.Background()
	e := startHandoverEnv(t)
	// River inserts only kinds it can work; the runner isn't started here, the test calls HandOver itself.
	jobs.Register(e.runner, func(context.Context, jobs.Job[campaign.HandoverJob]) error { return nil })
	store := repository.NewStore(e.db, e.runner)
	down := errors.New("connection refused")
	tests := []struct {
		name        string
		err         error
		last        bool
		wantErr     bool
		wantPending bool
		wantError   string
	}{
		{name: "accepted", wantPending: false},
		{name: "sender down", err: down, wantErr: true, wantPending: true},
		{name: "sender down on the last attempt", err: down, last: true, wantErr: true, wantError: "handover_unavailable"},
		{name: "rejected", err: &campaign.RejectedError{Code: "invalid_request"}, wantError: "handover_rejected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &dispatcher{id: uuid.New(), err: tt.err}
			svc := e.service(store, d)
			c := e.approved(ctx, t, store)
			if _, err := svc.Launch(ctx, e.t, e.actor, c.ID(), c.Version()); err != nil {
				t.Fatal(err)
			}
			if err := svc.HandOver(ctx, e.t, c.ID(), tt.last); (err != nil) != tt.wantErr {
				t.Fatalf("HandOver() = %v, want error %v", err, tt.wantErr)
			}
			got, err := store.Get(ctx, e.t, c.ID())
			if err != nil {
				t.Fatal(err)
			}
			if got.HandingOver() != tt.wantPending || got.HandoverError() != tt.wantError {
				t.Errorf("handing over %v, error %q; want %v, %q", got.HandingOver(), got.HandoverError(), tt.wantPending, tt.wantError)
			}
			// A second run after the outcome is settled doesn't call the sender again.
			calls := d.calls.Load()
			_ = svc.HandOver(ctx, e.t, c.ID(), false)
			if !tt.wantPending && d.calls.Load() != calls {
				t.Errorf("a settled handover called the sender again")
			}
		})
	}
}
