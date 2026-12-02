-- Members reachable on both channels, so a channel fallback can show its expected audience per channel
-- (DECISIONS.md, 41). Snapshots written before this read 0.

-- +goose Up
ALTER TABLE snapshot_status ADD COLUMN IF NOT EXISTS members_both UInt64 DEFAULT 0 AFTER members_email;

-- +goose Down
ALTER TABLE snapshot_status DROP COLUMN IF EXISTS members_both;
