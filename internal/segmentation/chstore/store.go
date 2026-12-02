package chstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/audience"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/ingest"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/snapshot"
)

var (
	_ audience.Counter = (*Store)(nil)
	_ snapshot.Store   = (*Store)(nil)
	_ ingest.Writer    = (*Store)(nil)
)

// The view needs the tenant; a query that forgets it doesn't run.
const view = "customer_features_v(tenant = {tenant:UUID})"

const timeFormat = "2006-01-02 15:04:05.000"

// Options configure the ClickHouse connections.
type Options struct {
	Addr             string
	Database         string
	User             string
	Password         string
	ReaderUser       string
	ReaderPassword   string
	MaxExecutionTime time.Duration
	MaxRowsToRead    uint64
	MaxMemoryUsage   string
	AsyncInsert      bool
}

// Store is the ClickHouse adapter. Rule queries use the read-only user with per-query limits;
// intake and snapshots use the writer.
type Store struct {
	writer driver.Conn
	reader driver.Conn
	limits clickhouse.Settings
	async  bool
}

// Open connects both users.
func Open(ctx context.Context, o Options) (*Store, error) {
	connect := func(user, password string) (driver.Conn, error) {
		conn, err := clickhouse.Open(&clickhouse.Options{
			Addr: []string{o.Addr},
			Auth: clickhouse.Auth{Database: o.Database, Username: user, Password: password},
		})
		if err != nil {
			return nil, err
		}
		return conn, nil
	}
	memory, err := parseBytes(o.MaxMemoryUsage)
	if err != nil {
		return nil, fmt.Errorf("max memory usage: %w", err)
	}
	w, err := connect(o.User, o.Password)
	if err != nil {
		return nil, fmt.Errorf("clickhouse writer: %w", err)
	}
	r, err := connect(o.ReaderUser, o.ReaderPassword)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("clickhouse reader: %w", err), w.Close())
	}
	s := &Store{
		writer: w,
		reader: r,
		async:  o.AsyncInsert,
		limits: clickhouse.Settings{
			"max_execution_time": int(o.MaxExecutionTime.Seconds()),
			"max_rows_to_read":   o.MaxRowsToRead,
			"max_memory_usage":   memory,
		},
	}
	return s, s.Ping(ctx)
}

// Ping checks both connections.
func (s *Store) Ping(ctx context.Context) error {
	return errors.Join(s.writer.Ping(ctx), s.reader.Ping(ctx))
}

// Close closes both connections.
func (s *Store) Close() error { return errors.Join(s.writer.Close(), s.reader.Close()) }

func (s *Store) readCtx(ctx context.Context, params clickhouse.Parameters) context.Context {
	return clickhouse.Context(ctx, clickhouse.WithParameters(params), clickhouse.WithSettings(s.limits))
}

func ruleParams(t tenant.ID, c compiled, asOf time.Time) clickhouse.Parameters {
	p := clickhouse.Parameters{"tenant": t.String(), "as_of": asOf.UTC().Format(timeFormat)}
	maps.Copy(p, c.params)
	return p
}

// reachableCounts counts members reachable on SMS, on email, and on both (DECISIONS.md, 41).
const reachableCounts = `countIf(sms_consent AND phone != ''), countIf(email_consent AND email != ''),
		countIf(sms_consent AND phone != '' AND email_consent AND email != '')`

// Reach counts a rule's audience.
func (s *Store) Reach(ctx context.Context, t tenant.ID, r rule.Rule, asOf time.Time, samples int) (audience.Reach, error) {
	c := compile(r)
	qctx := s.readCtx(ctx, ruleParams(t, c, asOf))
	var reach audience.Reach
	var total, sms, email, both uint64
	err := s.reader.QueryRow(qctx, `
		SELECT count(), `+reachableCounts+`
		FROM `+view+` WHERE `+c.where).Scan(&total, &sms, &email, &both)
	if err != nil {
		return reach, fmt.Errorf("reach: %w", err)
	}
	reach.Total, reach.SMS, reach.Email, reach.Both = int64(total), int64(sms), int64(email), int64(both) //nolint:gosec // counts fit in int64

	rows, err := s.reader.Query(qctx, `SELECT language, count() FROM `+view+` WHERE `+c.where+` GROUP BY language ORDER BY language`)
	if err != nil {
		return reach, fmt.Errorf("reach by language: %w", err)
	}
	reach.ByLanguage = map[string]int64{}
	for rows.Next() {
		var lang string
		var n uint64
		if err := rows.Scan(&lang, &n); err != nil {
			return reach, errors.Join(err, rows.Close())
		}
		reach.ByLanguage[lang] = int64(n) //nolint:gosec // counts fit in int64
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return reach, err
	}

	rows, err = s.reader.Query(qctx, `
		SELECT customer_id, first_name, city, language FROM `+view+` WHERE `+c.where+`
		ORDER BY cityHash64(customer_id) LIMIT `+strconv.Itoa(samples))
	if err != nil {
		return reach, fmt.Errorf("samples: %w", err)
	}
	for rows.Next() {
		var smp audience.Sample
		if err := rows.Scan(&smp.CustomerID, &smp.FirstName, &smp.City, &smp.Language); err != nil {
			return reach, errors.Join(err, rows.Close())
		}
		reach.Samples = append(reach.Samples, smp)
	}
	return reach, errors.Join(rows.Err(), rows.Close())
}

// Get returns a snapshot's status.
func (s *Store) Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*snapshot.Snapshot, error) {
	qctx := clickhouse.Context(ctx, clickhouse.WithParameters(clickhouse.Parameters{"tenant": t.String(), "id": id.String()}))
	var st snapshot.State
	var status string
	var sms, email, both uint64
	err := s.writer.QueryRow(qctx, `
		SELECT snapshot_id, rule, as_of, status, error, members_sms, members_email, members_both, updated_at
		FROM snapshot_status FINAL
		WHERE tenant_id = {tenant:UUID} AND snapshot_id = {id:UUID}`).
		Scan(&st.ID, &st.Rule, &st.AsOf, &status, &st.Error, &sms, &email, &both, &st.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, snapshot.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	st.Status = snapshot.Status(status)
	st.RuleHash = hashOf(st.Rule)
	st.Members = map[string]int64{"sms": int64(sms), "email": int64(email), "both": int64(both)} //nolint:gosec // counts fit in int64
	return snapshot.FromState(st), nil
}

// Save writes a snapshot's status.
func (s *Store) Save(ctx context.Context, t tenant.ID, snap *snapshot.Snapshot) error {
	st := snap.State()
	b, err := s.writer.PrepareBatch(ctx, `INSERT INTO snapshot_status
		(tenant_id, snapshot_id, rule, as_of, status, error, members_sms, members_email, members_both, updated_at)`)
	if err != nil {
		return err
	}
	err = b.Append(t.UUID(), st.ID, st.Rule, st.AsOf, string(st.Status), st.Error,
		uint64(max(st.Members["sms"], 0)), uint64(max(st.Members["email"], 0)), uint64(max(st.Members["both"], 0)), st.UpdatedAt) //nolint:gosec // clamped above
	if err != nil {
		return errors.Join(err, b.Abort())
	}
	return b.Send()
}

// Build freezes the rule's members into a Roaring bitmap. Earlier members of the same snapshot are
// removed first, so a re-run never mixes two builds.
func (s *Store) Build(ctx context.Context, t tenant.ID, id uuid.UUID, r rule.Rule, asOf time.Time) (map[string]int64, error) {
	c := compile(r)
	params := ruleParams(t, c, asOf)
	params["snapshot"] = id.String()
	qctx := clickhouse.Context(ctx, clickhouse.WithParameters(params))
	if err := s.writer.Exec(qctx, `DELETE FROM snapshots WHERE tenant_id = {tenant:UUID} AND snapshot_id = {snapshot:UUID}`); err != nil {
		return nil, fmt.Errorf("clear snapshot: %w", err)
	}
	if err := s.writer.Exec(qctx, `
		INSERT INTO snapshots (tenant_id, snapshot_id, channel, members)
		SELECT {tenant:UUID}, {snapshot:UUID}, 'all', groupBitmapState(customer_id)
		FROM `+view+` WHERE `+c.where); err != nil {
		return nil, fmt.Errorf("freeze snapshot: %w", err)
	}
	var sms, email, both uint64
	if err := s.writer.QueryRow(qctx, `
		SELECT `+reachableCounts+`
		FROM `+view+` WHERE `+c.where).Scan(&sms, &email, &both); err != nil {
		return nil, fmt.Errorf("count snapshot: %w", err)
	}
	return map[string]int64{"sms": int64(sms), "email": int64(email), "both": int64(both)}, nil //nolint:gosec // counts fit in int64
}

// Members returns members with a customer id above after. Customers deleted since the snapshot are
// left out, so a page can be shorter than limit; next and done come from the bitmap.
func (s *Store) Members(ctx context.Context, t tenant.ID, id uuid.UUID, channel string, after uint64, limit int) (snapshot.Page, error) {
	params := clickhouse.Parameters{"tenant": t.String(), "snapshot": id.String(),
		"after": strconv.FormatUint(after, 10), "limit": strconv.Itoa(limit)}
	var ids []uint64
	err := s.writer.QueryRow(clickhouse.Context(ctx, clickhouse.WithParameters(params)), `
		SELECT bitmapToArray(bitmapSubsetLimit(groupBitmapMergeState(members), {after:UInt64} + 1, {limit:UInt32}))
		FROM snapshots WHERE tenant_id = {tenant:UUID} AND snapshot_id = {snapshot:UUID} AND channel = 'all'`).Scan(&ids)
	if err != nil {
		return snapshot.Page{}, fmt.Errorf("snapshot ids: %w", err)
	}
	page := snapshot.Page{Next: after, Done: len(ids) < limit}
	if len(ids) == 0 {
		return page, nil
	}
	page.Next = ids[len(ids)-1]

	contact, consent := "phone", "sms_consent"
	if channel == "email" {
		contact, consent = "email", "email_consent"
	}
	params["ids"] = uintArray(ids)
	rows, err := s.writer.Query(clickhouse.Context(ctx, clickhouse.WithParameters(params)), `
		SELECT customer_id, `+contact+`, language, timezone, `+consent+`,
		       first_name, last_name, city, ifNull(last_cart_product, ''), ifNull(toString(last_cart_price), ''),
		       ifNull(toString(cart_item_count), ''), loyalty_tier
		FROM `+view+` WHERE customer_id IN {ids:Array(UInt64)} ORDER BY customer_id`)
	if err != nil {
		return page, fmt.Errorf("snapshot members: %w", err)
	}
	for rows.Next() {
		var m snapshot.Member
		var first, last, city, product, price, items, tier string
		if err := rows.Scan(&m.CustomerID, &m.Contact, &m.Language, &m.Timezone, &m.Consent,
			&first, &last, &city, &product, &price, &items, &tier); err != nil {
			return page, errors.Join(err, rows.Close())
		}
		m.Variables = map[string]string{
			"first_name": first, "last_name": last, "city": city, "last_cart_product": product,
			"last_cart_price": price, "cart_item_count": items, "loyalty_tier": tier,
		}
		page.Members = append(page.Members, m)
	}
	return page, errors.Join(rows.Err(), rows.Close())
}

func (s *Store) insertCtx(ctx context.Context, token string) context.Context {
	settings := clickhouse.Settings{}
	if s.async {
		settings["async_insert"] = 1
		settings["wait_for_async_insert"] = 1
	}
	if token != "" {
		settings["insert_deduplication_token"] = token
	}
	return clickhouse.Context(ctx, clickhouse.WithSettings(settings))
}

// WriteEvents stores events. A retried request with the same token is not inserted twice.
func (s *Store) WriteEvents(ctx context.Context, t tenant.ID, events []ingest.Event, token string) error {
	b, err := s.writer.PrepareBatch(s.insertCtx(ctx, token), `INSERT INTO events
		(tenant_id, event_id, customer_id, type, occurred_at, product, price, quantity, properties)`)
	if err != nil {
		return err
	}
	for _, e := range events {
		props := e.Properties
		if props == nil {
			props = map[string]string{}
		}
		if err := b.Append(t.UUID(), e.ID, e.CustomerID, e.Type, e.OccurredAt, e.Product,
			strconv.FormatFloat(e.Price, 'f', 2, 64), uint16(min(max(e.Quantity, 0), 65535)), props); err != nil { //nolint:gosec // clamped
			return errors.Join(err, b.Abort())
		}
	}
	return b.Send()
}

// WriteConsent stores consent changes.
func (s *Store) WriteConsent(ctx context.Context, t tenant.ID, changes []ingest.ConsentChange, token string) error {
	b, err := s.writer.PrepareBatch(s.insertCtx(ctx, token), `INSERT INTO consent
		(tenant_id, customer_id, channel, granted, source, changed_at)`)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err := b.Append(t.UUID(), c.CustomerID, c.Channel, c.Granted, c.Source, c.ChangedAt); err != nil {
			return errors.Join(err, b.Abort())
		}
	}
	return b.Send()
}

// UpsertCustomers stores customer profiles; the latest write wins.
func (s *Store) UpsertCustomers(ctx context.Context, t tenant.ID, customers []ingest.Customer, now time.Time) error {
	b, err := s.writer.PrepareBatch(ctx, `INSERT INTO customers
		(tenant_id, customer_id, first_name, last_name, email, phone, city, language, timezone, loyalty_tier, signup_at, updated_at)`)
	if err != nil {
		return err
	}
	for _, c := range customers {
		if err := b.Append(t.UUID(), c.ID, c.FirstName, c.LastName, c.Email, c.Phone, c.City, c.Language,
			c.Timezone, c.LoyaltyTier, c.SignupAt, now); err != nil {
			return errors.Join(err, b.Abort())
		}
	}
	return b.Send()
}

// parseBytes reads sizes such as "512MB" or "1GB" (powers of 1024) or a plain number of bytes.
func parseBytes(s string) (uint64, error) {
	units := []struct {
		suffix string
		mult   uint64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}}
	v := strings.ToUpper(strings.TrimSpace(s))
	for _, u := range units {
		if n, ok := strings.CutSuffix(v, u.suffix); ok {
			x, err := strconv.ParseUint(strings.TrimSpace(n), 10, 64)
			return x * u.mult, err
		}
	}
	return strconv.ParseUint(v, 10, 64)
}

func uintArray(ids []uint64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(id, 10)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func hashOf(ruleJSON string) string {
	// Stored rules are normalized, so hashing the text gives the same hash as rule.Rule.Hash.
	return rule.HashJSON([]byte(ruleJSON))
}

// Consent returns a customer's latest consent per channel. A channel without a row has no consent.
func (s *Store) Consent(ctx context.Context, t tenant.ID, customer uint64) (map[string]bool, error) {
	qctx := clickhouse.Context(ctx, clickhouse.WithParameters(clickhouse.Parameters{"tenant": t.String(), "customer": strconv.FormatUint(customer, 10)}))
	rows, err := s.reader.Query(qctx, `SELECT channel, argMax(granted, changed_at) FROM consent
		WHERE tenant_id = {tenant:UUID} AND customer_id = {customer:UInt64} GROUP BY channel`)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{"sms": false, "email": false}
	for rows.Next() {
		var ch string
		var granted bool
		if err := rows.Scan(&ch, &granted); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		out[ch] = granted
	}
	return out, errors.Join(rows.Err(), rows.Close())
}
