// Package pg is the Postgres access layer. The pool is never exported: queries run inside InTenant
// (row-level security sees the tenant) or InGlobal (global tables only), so a query without a tenant
// can't reach tenant-owned rows (DECISIONS.md, 32).
package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// DB is a connection pool.
type DB struct {
	pool *pgxpool.Pool
}

// Open connects to url.
func Open(ctx context.Context, url string, maxConns, minConns int32) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = minConns
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &DB{pool: pool}, nil
}

// Close closes the pool.
func (db *DB) Close() { db.pool.Close() }

// Ping checks the connection; it is a readiness check.
func (db *DB) Ping(ctx context.Context) error { return db.pool.Ping(ctx) }

// Tx is a transaction handed to stores.
type Tx struct {
	tx     pgx.Tx
	tenant tenant.ID
}

// Exec runs a statement.
func (t Tx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return t.tx.Exec(ctx, sql, args...)
}

// Query runs a query returning rows.
func (t Tx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return t.tx.Query(ctx, sql, args...)
}

// QueryRow runs a query returning at most one row.
func (t Tx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.tx.QueryRow(ctx, sql, args...)
}

// SendBatch sends queued queries in one round trip.
func (t Tx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return t.tx.SendBatch(ctx, b)
}

// Tenant returns the tenant of an InTenant transaction (zero for InGlobal).
func (t Tx) Tenant() tenant.ID { return t.tenant }

// PGX returns the underlying transaction for libraries that need it (the job queue inserts jobs in
// the same transaction).
func (t Tx) PGX() pgx.Tx { return t.tx }

// InTenant runs fn in a transaction where row-level security sees t. The transaction commits when fn
// returns nil.
func (db *DB) InTenant(ctx context.Context, t tenant.ID, fn func(Tx) error) error {
	if t.IsZero() {
		return tenant.ErrMissing
	}
	return db.inTx(ctx, t, fn)
}

// InGlobal runs fn in a transaction without a tenant. Only global tables (tenants, users, sessions) are
// usable: tenant-owned tables raise an error because app.current_tenant() is unset.
func (db *DB) InGlobal(ctx context.Context, fn func(Tx) error) error {
	return db.inTx(ctx, tenant.ID{}, fn)
}

func (db *DB) inTx(ctx context.Context, t tenant.ID, fn func(Tx) error) (err error) {
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, ignoreClosed(tx.Rollback(context.WithoutCancel(ctx))))
		}
	}()
	if !t.IsZero() {
		if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", t.String()); err != nil {
			return err
		}
	}
	if err = fn(Tx{tx: tx, tenant: t}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func ignoreClosed(err error) error {
	if errors.Is(err, pgx.ErrTxClosed) {
		return nil
	}
	return err
}

// Unique-violation and serialization codes callers branch on.
const (
	CodeUniqueViolation       = "23505"
	CodeForeignKeyViolation   = "23503"
	CodeCheckViolation        = "23514"
	CodeInsufficientPrivilege = "42501"
)

// HasCode reports whether err is a Postgres error with the given SQLSTATE.
func HasCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}

// WithLock runs fn while holding a session-level advisory lock, on one connection. It returns false
// without running fn when another session holds the lock (leader election for singletons such as the
// feeder).
func (db *DB) WithLock(ctx context.Context, key int64, fn func(ctx context.Context) error) (bool, error) {
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got); err != nil || !got {
		return false, err
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, key) }()
	return true, fn(ctx)
}
