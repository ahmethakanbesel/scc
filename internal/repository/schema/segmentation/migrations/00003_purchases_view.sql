-- Purchases of one tenant, for totals limited to a recent window ("spent 250 or more in the last month",
-- docs/segment-rules.md). Like customer_features_v, the tenant is a required parameter, so a rule query
-- that reads purchases can't leave it out. FINAL counts a repeated event_id once.

-- +goose Up
CREATE VIEW IF NOT EXISTS purchases_v AS
SELECT customer_id, amount, occurred_at
FROM purchases FINAL
WHERE tenant_id = {tenant:UUID};

-- +goose Down
DROP VIEW IF EXISTS purchases_v;
