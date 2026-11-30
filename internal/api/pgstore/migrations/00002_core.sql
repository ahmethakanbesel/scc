-- Users, access, settings and campaigns. Tenant-owned tables follow DECISIONS.md, 32: tenant_id first
-- in the primary key, defaulting to the transaction's tenant, row-level security forced, composite
-- foreign keys, and no UPDATE on tenant_id. Global tables are read before a tenant is chosen (sign-in,
-- the tenant switcher, ingest key checks) and hold access metadata only.

-- +goose Up

-- Global ----------------------------------------------------------------------------------------

CREATE TABLE users (
  id            uuid PRIMARY KEY,
  email         text NOT NULL,
  name          text NOT NULL,
  password_hash text NOT NULL,
  locale        text NOT NULL DEFAULT 'tr' CHECK (locale IN ('tr', 'en')),
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email ON users (lower(email));
GRANT UPDATE (name, password_hash, locale) ON users TO scc_app;
REVOKE DELETE ON users FROM scc_app;

CREATE TABLE sessions (
  token_hash   text PRIMARY KEY,
  user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user ON sessions (user_id);
GRANT UPDATE (expires_at, last_seen_at) ON sessions TO scc_app;

-- A user's role and channel permissions in one tenant (RBAC, DECISIONS.md 21).
CREATE TABLE memberships (
  tenant_id  uuid NOT NULL REFERENCES tenants (id),
  user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  role       text NOT NULL CHECK (role IN ('admin', 'marketer', 'viewer')),
  channels   text[] NOT NULL DEFAULT '{}' CHECK (channels <@ ARRAY['sms', 'email']),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id)
);
CREATE INDEX memberships_user ON memberships (user_id);
GRANT UPDATE (role, channels) ON memberships TO scc_app;

-- Secret ingest keys (DECISIONS.md, 34): scc_ik_<id>_<secret>; only a hash of the secret is stored.
CREATE TABLE ingest_keys (
  id           text PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants (id),
  name         text NOT NULL,
  secret_hash  text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  revoked_at   timestamptz
);
GRANT UPDATE (last_used_at, revoked_at) ON ingest_keys TO scc_app;
REVOKE DELETE ON ingest_keys FROM scc_app;

-- Tenant-owned ----------------------------------------------------------------------------------

CREATE TABLE settings (
  tenant_id          uuid NOT NULL DEFAULT app.current_tenant() REFERENCES tenants (id),
  enabled_languages  text[] NOT NULL DEFAULT ARRAY['tr', 'en'],
  fallback_language  text NOT NULL DEFAULT 'tr',
  timezone           text NOT NULL DEFAULT 'Europe/Istanbul',
  quiet_hours_start  time,
  quiet_hours_end    time,
  version            integer NOT NULL DEFAULT 1,
  updated_by         uuid REFERENCES users (id),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id),
  CHECK (fallback_language = ANY (enabled_languages)),
  CHECK ((quiet_hours_start IS NULL) = (quiet_hours_end IS NULL))
);
GRANT UPDATE (enabled_languages, fallback_language, timezone, quiet_hours_start, quiet_hours_end, version, updated_by, updated_at) ON settings TO scc_app;

CREATE TABLE campaigns (
  tenant_id     uuid NOT NULL DEFAULT app.current_tenant() REFERENCES tenants (id),
  id            uuid NOT NULL,
  name          text NOT NULL,
  brief         text NOT NULL,
  status        text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'ready', 'approved', 'launched', 'cancelled')),
  plan          jsonb,
  plan_hash     text,
  languages     text[] NOT NULL,
  schedule_at   timestamptz,
  launched_at   timestamptz,
  dispatch_id   uuid,
  created_by    uuid NOT NULL REFERENCES users (id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  version       integer NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id, id)
);
CREATE INDEX campaigns_recent ON campaigns (tenant_id, created_at DESC);
GRANT UPDATE (name, brief, status, plan, plan_hash, languages, schedule_at, launched_at, dispatch_id, updated_at, version) ON campaigns TO scc_app;

-- One piece per channel × language × variant.
CREATE TABLE campaign_content (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  campaign_id uuid NOT NULL,
  channel     text NOT NULL CHECK (channel IN ('sms', 'email')),
  language    text NOT NULL,
  variant     text NOT NULL,
  fields      jsonb NOT NULL DEFAULT '{}', -- sms: text; email: subject, preview, headline, body, button
  status      text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'generating', 'valid', 'invalid', 'failed', 'stale')),
  source      text NOT NULL DEFAULT 'llm' CHECK (source IN ('llm', 'manual')),
  checks      jsonb NOT NULL DEFAULT '[]',
  updated_at  timestamptz NOT NULL DEFAULT now(),
  version     integer NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id, campaign_id, channel, language, variant),
  FOREIGN KEY (tenant_id, campaign_id) REFERENCES campaigns (tenant_id, id) ON DELETE CASCADE
);
GRANT UPDATE (fields, status, source, checks, updated_at, version) ON campaign_content TO scc_app;

-- Who approved which exact content.
CREATE TABLE approvals (
  tenant_id    uuid NOT NULL DEFAULT app.current_tenant(),
  id           uuid NOT NULL,
  campaign_id  uuid NOT NULL,
  content_hash text NOT NULL,
  approved_by  uuid NOT NULL REFERENCES users (id),
  approved_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  FOREIGN KEY (tenant_id, campaign_id) REFERENCES campaigns (tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE audit_log (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  id          uuid NOT NULL,
  actor_id    uuid REFERENCES users (id),
  action      text NOT NULL,
  target_type text NOT NULL,
  target_id   text NOT NULL,
  details     jsonb NOT NULL DEFAULT '{}',
  at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id)
);
REVOKE DELETE ON audit_log FROM scc_app;

CREATE TABLE llm_calls (
  tenant_id         uuid NOT NULL DEFAULT app.current_tenant(),
  id                uuid NOT NULL,
  campaign_id       uuid,
  prompt_id         text NOT NULL,
  prompt_version    integer NOT NULL,
  template_hash     text NOT NULL,
  schema_hash       text NOT NULL,
  provider          text NOT NULL,
  model             text NOT NULL,
  effort            text NOT NULL,
  max_tokens        integer NOT NULL,
  input_vars        jsonb NOT NULL,
  raw_output        text NOT NULL DEFAULT '',
  parsed_output     jsonb,
  stop_reason       text NOT NULL DEFAULT '',
  outcome           text NOT NULL,
  validation_errors jsonb NOT NULL DEFAULT '[]',
  attempt           integer NOT NULL,
  input_tokens      integer NOT NULL DEFAULT 0,
  output_tokens     integer NOT NULL DEFAULT 0,
  cache_read_tokens integer NOT NULL DEFAULT 0,
  latency_ms        integer NOT NULL DEFAULT 0,
  ttft_ms           integer,
  created_at        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id)
);
CREATE INDEX llm_calls_campaign ON llm_calls (tenant_id, campaign_id);
CREATE INDEX llm_calls_created ON llm_calls (created_at);

CREATE TABLE idempotency_keys (
  tenant_id    uuid NOT NULL DEFAULT app.current_tenant(),
  key          text NOT NULL,
  user_id      uuid NOT NULL REFERENCES users (id),
  route        text NOT NULL,
  request_hash text NOT NULL,
  status_code  integer,
  response     bytea,
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, key)
);
GRANT UPDATE (status_code, response) ON idempotency_keys TO scc_app;

-- Row-level security on every tenant-owned table.
-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['settings', 'campaigns', 'campaign_content', 'approvals', 'audit_log', 'llm_calls', 'idempotency_keys'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE idempotency_keys, llm_calls, audit_log, approvals, campaign_content, campaigns, settings, ingest_keys, memberships, sessions, users;
