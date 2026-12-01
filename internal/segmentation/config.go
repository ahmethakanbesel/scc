package segmentation

import (
	"fmt"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the segmentation service configuration.
type Config struct {
	config.Server
	config.Internal
	config.Valkey

	ClickHouseAddr             string        `env:"CLICKHOUSE_ADDR" default:"clickhouse:9000"`
	ClickHouseDatabase         string        `env:"CLICKHOUSE_DATABASE" default:"scc"`
	ClickHouseUser             string        `env:"CLICKHOUSE_USER" default:"scc_writer" desc:"Event intake and freezing segments"`
	ClickHousePassword         string        `env:"CLICKHOUSE_PASSWORD" default:"scc" required:"prod"`
	ClickHouseReadonlyUser     string        `env:"CLICKHOUSE_READONLY_USER" default:"scc_reader" desc:"Rule queries"`
	ClickHouseReadonlyPassword string        `env:"CLICKHOUSE_READONLY_PASSWORD" default:"scc" required:"prod"`
	ClickHouseMaxExecutionTime time.Duration `env:"CLICKHOUSE_MAX_EXECUTION_TIME" default:"5s" desc:"Per-query limit"`
	ClickHouseMaxRowsToRead    uint64        `env:"CLICKHOUSE_MAX_ROWS_TO_READ" default:"100000000" desc:"Per-query limit"`
	ClickHouseMaxMemoryUsage   string        `env:"CLICKHOUSE_MAX_MEMORY_USAGE" default:"1GB" desc:"Per-query limit"`
	ClickHouseAsyncInsert      bool          `env:"CLICKHOUSE_ASYNC_INSERT" default:"true" desc:"Event intake waits for async inserts to be stored"`
	IngestMode                 string        `env:"INGEST_MODE" default:"kafka" test:"direct" desc:"kafka: intake appends to Kafka and ClickHouse consumes it; direct: intake writes to ClickHouse"`
	KafkaBrokers               []string      `env:"KAFKA_BROKERS" default:"kafka:9092" envSeparator:"," desc:"Comma-separated"`
	KafkaPartitions            int32         `env:"KAFKA_PARTITIONS" default:"6" desc:"Partitions per topic when migrate creates them"`
	KafkaProduceTimeout        time.Duration `env:"KAFKA_PRODUCE_TIMEOUT" default:"5s" desc:"How long intake waits for the brokers before answering retry"`

	PreviewTimeout         time.Duration `env:"PREVIEW_TIMEOUT" default:"5s"`
	PreviewCacheTTL        time.Duration `env:"PREVIEW_CACHE_TTL" default:"60s" desc:"Cached by rule hash"`
	PreviewSampleSize      int           `env:"PREVIEW_SAMPLE_SIZE" default:"10"`
	PreviewMaxConcurrency  int           `env:"PREVIEW_MAX_CONCURRENCY" default:"8"`
	SnapshotMaxConcurrency int           `env:"SNAPSHOT_MAX_CONCURRENCY" default:"2"`
	MembersPageMax         int           `env:"MEMBERS_PAGE_MAX" default:"5000"`
	RuleMaxDepth           int           `env:"RULE_MAX_DEPTH" default:"3" desc:"Also goes into the LLM schema"`
	RuleMaxConditions      int           `env:"RULE_MAX_CONDITIONS" default:"20" desc:"Also goes into the LLM schema"`
	RuleMaxInValues        int           `env:"RULE_MAX_IN_VALUES" default:"100" desc:"Also goes into the LLM schema"`
	IngestMaxBatch         int           `env:"INGEST_MAX_BATCH" default:"10000"`
	IngestMaxBodyBytes     int64         `env:"INGEST_MAX_BODY_BYTES" default:"1048576" desc:"Checked before and after decompression"`
	IngestMaxProperties    int           `env:"INGEST_MAX_PROPERTIES" default:"50" desc:"Per event"`
	IngestRatePerSecond    int           `env:"INGEST_RATE_PER_SECOND" default:"200" desc:"Requests per ingest key"`
	IngestFutureClamp      time.Duration `env:"INGEST_FUTURE_CLAMP" default:"23h" desc:"Timestamps further ahead are clamped to now"`
	IngestMaxEventAge      time.Duration `env:"INGEST_MAX_EVENT_AGE" default:"8760h" desc:"Older events are dropped"`
	IngestKeyCacheTTL      time.Duration `env:"INGEST_KEY_CACHE_TTL" default:"60s"`
	APIURL                 string        `env:"API_URL" default:"http://api:8080" desc:"Verifies ingest keys"`
}

// Validate checks values that tags can't express.
func (c *Config) Validate(_ config.Stage) error {
	if c.IngestMode != "kafka" && c.IngestMode != "direct" {
		return fmt.Errorf("INGEST_MODE: %q is not kafka or direct", c.IngestMode)
	}
	return nil
}
