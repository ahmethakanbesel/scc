// Package jobs runs durable jobs on River, a Postgres-backed queue, behind a narrow interface
// (DECISIONS.md, 14). Jobs are inserted in the same transaction as the rows they act on.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
)

// Args are a job's arguments; Kind names the job.
type Args = river.JobArgs

// Job is a running job.
type Job[T Args] struct {
	Args        T
	Attempt     int
	MaxAttempts int
}

// LastAttempt reports whether a failure now is final.
func (j Job[T]) LastAttempt() bool { return j.Attempt >= j.MaxAttempts }

// Opts are insert options.
type Opts struct {
	Queue       string
	ScheduledAt time.Time
	MaxAttempts int
	// Unique makes a second insert of the same kind and args a no-op while the first is pending.
	Unique bool
}

// Snooze runs the job again after d without using an attempt.
func Snooze(d time.Duration) error { return river.JobSnooze(d) }

// Cancel stops the job for good.
func Cancel(err error) error { return river.JobCancel(err) }

// Config configures the runner.
type Config struct {
	Queues      map[string]int // queue → workers in this process
	MaxAttempts int
	// Backoff is the wait before retry number attempt.
	Backoff func(attempt int) time.Duration
	Logger  *slog.Logger
}

// Runner inserts and works jobs.
type Runner struct {
	pool    *pgxpool.Pool
	client  *river.Client[pgx.Tx]
	workers *river.Workers
}

// New opens a pool for River and builds the client. Register workers before Start.
func New(ctx context.Context, url string, maxConns int32, cfg Config) (*Runner, error) {
	pcfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	pcfg.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, err
	}
	queues := map[string]river.QueueConfig{}
	for q, n := range cfg.Queues {
		queues[q] = river.QueueConfig{MaxWorkers: max(n, 1), FetchPollInterval: 100 * time.Millisecond}
	}
	workers := river.NewWorkers()
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:                      queues,
		Workers:                     workers,
		MaxAttempts:                 cfg.MaxAttempts,
		RetryPolicy:                 retryPolicy{cfg.Backoff},
		Logger:                      cfg.Logger,
		CompletedJobRetentionPeriod: time.Hour,
		FetchCooldown:               20 * time.Millisecond,
		FetchPollInterval:           100 * time.Millisecond,
		JobTimeout:                  2 * time.Minute,
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Runner{pool: pool, client: client, workers: workers}, nil
}

type retryPolicy struct{ backoff func(int) time.Duration }

func (p retryPolicy) NextRetry(job *rivertype.JobRow) time.Time {
	return time.Now().Add(p.backoff(job.Attempt)) //nolint:forbidigo // River asks for an absolute time
}

// Register adds a worker for jobs of type T.
func Register[T Args](r *Runner, work func(ctx context.Context, job Job[T]) error) {
	river.AddWorker(r.workers, river.WorkFunc(func(ctx context.Context, j *river.Job[T]) error {
		return work(ctx, Job[T]{Args: j.Args, Attempt: j.Attempt, MaxAttempts: j.MaxAttempts})
	}))
}

func params(args Args, o Opts) river.InsertManyParams {
	opts := &river.InsertOpts{Queue: o.Queue, ScheduledAt: o.ScheduledAt, MaxAttempts: o.MaxAttempts}
	if o.Unique {
		opts.UniqueOpts = river.UniqueOpts{ByArgs: true}
	}
	return river.InsertManyParams{Args: args, InsertOpts: opts}
}

// InsertTx inserts a job inside tx.
func (r *Runner) InsertTx(ctx context.Context, tx pg.Tx, args Args, o Opts) error {
	_, err := r.client.InsertTx(ctx, tx.PGX(), args, params(args, o).InsertOpts)
	return err
}

// InsertManyTx inserts jobs inside tx with the same options.
func (r *Runner) InsertManyTx(ctx context.Context, tx pg.Tx, args []Args, o Opts) error {
	if len(args) == 0 {
		return nil
	}
	ps := make([]river.InsertManyParams, len(args))
	for i, a := range args {
		ps[i] = params(a, o)
	}
	_, err := r.client.InsertManyFastTx(ctx, tx.PGX(), ps)
	return err
}

// Insert inserts a job in its own transaction.
func (r *Runner) Insert(ctx context.Context, args Args, o Opts) error {
	_, err := r.client.Insert(ctx, args, params(args, o).InsertOpts)
	return err
}

// Ready counts jobs of a queue that are available or running.
func (r *Runner) Ready(ctx context.Context, queue string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE queue = $1 AND state IN ('available', 'running')`, queue).Scan(&n)
	return n, err
}

// Run works jobs until ctx ends, then stops after the jobs in flight.
func (r *Runner) Run(ctx context.Context) error {
	if err := r.client.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	err := r.client.Stop(stopCtx)
	r.pool.Close()
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// Migrate creates or updates River's tables and lets appRole use them.
func Migrate(ctx context.Context, ownerURL, appRole string, log *slog.Logger) error {
	pool, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	m, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Logger: log})
	if err != nil {
		return err
	}
	res, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("river migrate: %w", err)
	}
	for _, v := range res.Versions {
		log.InfoContext(ctx, "river migration applied", "version", v.Version)
	}
	_, err = pool.Exec(ctx, fmt.Sprintf(`DO $$
DECLARE t text;
BEGIN
  FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'river%%' LOOP
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %%I TO %s', t);
  END LOOP;
  GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO %s;
END $$`, pgx.Identifier{appRole}.Sanitize(), pgx.Identifier{appRole}.Sanitize()))
	return err
}
