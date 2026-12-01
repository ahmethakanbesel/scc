// Package migrate runs goose migrations embedded in each service's store.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2" // registers the "clickhouse" database/sql driver
	_ "github.com/jackc/pgx/v5/stdlib"         // registers the "pgx" database/sql driver
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

// Postgres applies every migration in fsys to the database at url (connecting as the owner).
func Postgres(ctx context.Context, url string, fsys fs.FS, log *slog.Logger) error {
	return up(ctx, "pgx", url, database.DialectPostgres, fsys, log)
}

// ClickHouse applies every migration in fsys to the ClickHouse database at dsn.
func ClickHouse(ctx context.Context, dsn string, fsys fs.FS, log *slog.Logger) error {
	return up(ctx, "clickhouse", dsn, database.DialectClickHouse, fsys, log)
}

func up(ctx context.Context, driver, dsn string, dialect database.Dialect, fsys fs.FS, log *slog.Logger) (err error) {
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := waitFor(ctx, db, log); err != nil {
		return err
	}
	p, err := goose.NewProvider(dialect, db, fsys)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	results, err := p.Up(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	for _, r := range results {
		log.InfoContext(ctx, "migration applied", "source", r.Source.Path, "ms", r.Duration.Milliseconds())
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	log.InfoContext(ctx, "database up to date", "version", v)
	return nil
}

// waitFor pings the database until it answers or a minute has passed: on a first start a database
// container restarts once after initialising, and migrations shouldn't fail on that.
func waitFor(ctx context.Context, db *sql.DB, log *slog.Logger) error {
	deadline := time.Now().Add(time.Minute) //nolint:forbidigo // wall-clock wait at startup
	for {
		err := db.PingContext(ctx)
		if err == nil || time.Now().After(deadline) { //nolint:forbidigo // wall-clock wait at startup
			return err
		}
		log.InfoContext(ctx, "waiting for the database", "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
