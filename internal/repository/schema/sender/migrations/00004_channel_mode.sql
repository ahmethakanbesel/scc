-- A dispatch's channel mode (DECISIONS.md, 41): 'all' sends on every channel, 'first_available' sends
-- each customer one message on the first channel that reaches them. Existing dispatches are 'all'.

-- +goose Up
ALTER TABLE dispatches ADD COLUMN channel_mode text NOT NULL DEFAULT 'all' CHECK (channel_mode IN ('all', 'first_available'));

-- +goose Down
ALTER TABLE dispatches DROP COLUMN channel_mode;
