package testinfra

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Postgres is a running Postgres with the scc roles and the api and sender databases created by
// build/postgres/init.sh.
type Postgres struct {
	host string
}

// StartPostgres starts Postgres for the test and stops it afterwards. It skips in -short mode.
func StartPostgres(t *testing.T) Postgres {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()
	c, err := testcontainers.Run(ctx, "postgres:18-alpine",
		testcontainers.WithEnv(map[string]string{
			"POSTGRES_USER": "postgres", "POSTGRES_PASSWORD": "postgres",
			"SCC_OWNER_PASSWORD": "scc", "SCC_APP_PASSWORD": "scc",
		}),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath: filepath.Join(repoRoot(), "build", "postgres", "init.sh"), ContainerFilePath: "/docker-entrypoint-initdb.d/init.sh", FileMode: 0o755,
		}),
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").
			WithOccurrence(2).WithStartupTimeout(2*time.Minute)),
	)
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	host, err := c.PortEndpoint(ctx, "5432/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	return Postgres{host: host}
}

// OwnerURL connects to db as scc_owner (migrations).
func (p Postgres) OwnerURL(db string) string { return p.url("scc_owner", db) }

// AppURL connects to db as scc_app (what services use).
func (p Postgres) AppURL(db string) string { return p.url("scc_app", db) }

// AdminURL connects to db as the superuser (test setup only).
func (p Postgres) AdminURL(db string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword("postgres", "postgres"), Host: p.host, Path: "/" + db, RawQuery: "sslmode=disable"}
	return u.String()
}

func (p Postgres) url(user, db string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(user, "scc"), Host: p.host, Path: "/" + db, RawQuery: "sslmode=disable"}
	return u.String()
}

// String is for logs.
func (p Postgres) String() string { return "postgres at " + p.host }
