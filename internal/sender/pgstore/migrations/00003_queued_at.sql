-- A message's place in the admission queue and its send deadline count from when it was last queued,
-- which a manual retry resets. created_at stays the creation time and can't be changed by the app.

-- +goose Up
ALTER TABLE messages ADD COLUMN queued_at timestamptz NOT NULL DEFAULT now();
-- The backfill spans every tenant, so row-level security is lifted for the owner only inside this
-- migration's transaction.
ALTER TABLE messages NO FORCE ROW LEVEL SECURITY;
UPDATE messages SET queued_at = created_at;
ALTER TABLE messages FORCE ROW LEVEL SECURITY;
GRANT UPDATE (queued_at) ON messages TO scc_app;

DROP INDEX messages_waiting;
-- The feeder looks for messages waiting for admission, longest queued first.
CREATE INDEX messages_waiting ON messages (tenant_id, channel, queued_at, id) WHERE status = 'queued' AND admitted_at IS NULL;

-- +goose Down
DROP INDEX messages_waiting;
CREATE INDEX messages_waiting ON messages (tenant_id, channel, created_at, id) WHERE status = 'queued' AND admitted_at IS NULL;
ALTER TABLE messages DROP COLUMN queued_at;
