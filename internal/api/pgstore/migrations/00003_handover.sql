-- Launch hands over to the sender through a River job (DECISIONS.md, 39). River's own tables are
-- created by jobs.Migrate in the same migrate command.

-- +goose Up
ALTER TABLE campaigns ADD COLUMN handover_error text NOT NULL DEFAULT '';
GRANT UPDATE (handover_error) ON campaigns TO scc_app;

-- +goose Down
ALTER TABLE campaigns DROP COLUMN handover_error;
