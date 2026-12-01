// Package testinfra starts real databases in containers for integration tests (testcontainers).
package testinfra

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// ClickHouse is a running ClickHouse with the scc users from build/clickhouse/users.xml.
type ClickHouse struct {
	Addr string
}

// StartClickHouse starts ClickHouse for the test and stops it afterwards. It skips in -short mode.
func StartClickHouse(t *testing.T) ClickHouse {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()
	c, err := testcontainers.Run(ctx, "clickhouse/clickhouse-server:26.8",
		testcontainers.WithEnv(map[string]string{
			"CLICKHOUSE_DB": "scc", "CLICKHOUSE_USER": "admin", "CLICKHOUSE_PASSWORD": "admin",
			"SCC_WRITER_PASSWORD": "scc", "SCC_READER_PASSWORD": "scc",
			// No broker in tests: the Kafka tables exist but stay idle; stores write directly.
			"SCC_KAFKA_BROKERS": "127.0.0.1:1",
		}),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath: filepath.Join(repoRoot(), "build", "clickhouse", "users.xml"), ContainerFilePath: "/etc/clickhouse-server/users.d/scc.xml", FileMode: 0o644,
		}, testcontainers.ContainerFile{
			HostFilePath: filepath.Join(repoRoot(), "build", "clickhouse", "kafka.xml"), ContainerFilePath: "/etc/clickhouse-server/config.d/kafka.xml", FileMode: 0o644,
		}),
		testcontainers.WithExposedPorts("9000/tcp", "8123/tcp"),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/ping").WithPort("8123/tcp").WithStartupTimeout(2*time.Minute)),
	)
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatalf("start clickhouse: %v", err)
	}
	addr, err := c.PortEndpoint(ctx, "9000/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	return ClickHouse{Addr: addr}
}

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}
