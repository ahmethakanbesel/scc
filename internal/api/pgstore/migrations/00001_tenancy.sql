-- Tenancy foundations (DECISIONS.md, 32). Runs as scc_owner.

-- +goose Up
CREATE SCHEMA app;
GRANT USAGE ON SCHEMA app TO scc_app;

-- The tenant of the current transaction, set by pg.InTenant. Raises when unset, so a query without a
-- tenant fails closed.
-- +goose StatementBegin
CREATE FUNCTION app.current_tenant() RETURNS uuid
LANGUAGE plpgsql STABLE AS $$
DECLARE
  v text := current_setting('app.tenant_id', true);
BEGIN
  IF v IS NULL OR v = '' THEN
    RAISE EXCEPTION 'app.tenant_id is not set' USING ERRCODE = 'insufficient_privilege';
  END IF;
  RETURN v::uuid;
END
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION app.current_tenant() TO scc_app;

-- No UPDATE by default: each table grants UPDATE on its columns except tenant_id.
ALTER DEFAULT PRIVILEGES FOR ROLE scc_owner IN SCHEMA public GRANT SELECT, INSERT, DELETE ON TABLES TO scc_app;
ALTER DEFAULT PRIVILEGES FOR ROLE scc_owner IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO scc_app;

-- Global: one row per client brand.
CREATE TABLE tenants (
  id         uuid PRIMARY KEY,
  slug       text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
  name       text NOT NULL,
  status     text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
  created_at timestamptz NOT NULL DEFAULT now()
);
REVOKE INSERT, DELETE ON tenants FROM scc_app;

-- +goose Down
DROP TABLE tenants;
DROP FUNCTION app.current_tenant();
DROP SCHEMA app;
