// Package migrate runs goose migrations embedded in each service's store.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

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
