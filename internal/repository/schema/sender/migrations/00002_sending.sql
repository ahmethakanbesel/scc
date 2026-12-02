-- Dispatches and messages (docs/architecture.md, sender). Tenant-owned tables follow DECISIONS.md, 32.

-- +goose Up
CREATE TABLE dispatches (
  tenant_id          uuid NOT NULL DEFAULT app.current_tenant(),
  id                 uuid NOT NULL,
  campaign_id        uuid NOT NULL,
  name               text NOT NULL,
  status             text NOT NULL CHECK (status IN ('scheduled', 'freezing', 'sending', 'paused', 'completed', 'cancelled', 'failed')),
  pause_reason       text NOT NULL DEFAULT '',
  segment            jsonb NOT NULL,
  channels           text[] NOT NULL,
  variants           jsonb NOT NULL,
  campaign_vars      jsonb NOT NULL,
  pieces             jsonb NOT NULL,
  languages          text[] NOT NULL,
  fallback_language  text NOT NULL,
  timezone           text NOT NULL,
  quiet_hours_start  text NOT NULL DEFAULT '',
  quiet_hours_end    text NOT NULL DEFAULT '',
  send_at            timestamptz NOT NULL,
  members            jsonb NOT NULL DEFAULT '{}',
  cursors            jsonb NOT NULL DEFAULT '{}',
  fanout_done        text[] NOT NULL DEFAULT '{}',
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  completed_at       timestamptz,
  version            integer NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (tenant_id, campaign_id)
);
GRANT UPDATE (status, pause_reason, members, cursors, fanout_done, updated_at, completed_at, version) ON dispatches TO scc_app;

CREATE TABLE messages (
  tenant_id           uuid NOT NULL DEFAULT app.current_tenant(),
  id                  uuid NOT NULL,
  dispatch_id         uuid NOT NULL,
  customer_id         bigint NOT NULL,
  channel             text NOT NULL CHECK (channel IN ('sms', 'email')),
  language            text NOT NULL,
  variant             text NOT NULL,
  contact             text NOT NULL,
  timezone            text NOT NULL,
  rendered            jsonb NOT NULL,
  status              text NOT NULL CHECK (status IN ('queued', 'sending', 'sent', 'retrying', 'failed', 'dead', 'skipped', 'cancelled', 'delivered', 'undelivered')),
  skip_reason         text NOT NULL DEFAULT '',
  wait_reason         text NOT NULL DEFAULT '',
  attempts            integer NOT NULL DEFAULT 0,
  generation          integer NOT NULL DEFAULT 1,
  admitted_at         timestamptz,
  provider_message_id text NOT NULL DEFAULT '',
  last_error          text NOT NULL DEFAULT '',
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  sent_at             timestamptz,
  delivered_at        timestamptz,
  opened_at           timestamptz,
  clicked_at          timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (tenant_id, dispatch_id, customer_id, channel),
  FOREIGN KEY (tenant_id, dispatch_id) REFERENCES dispatches (tenant_id, id)
);
-- The feeder looks for messages waiting for admission, oldest first.
CREATE INDEX messages_waiting ON messages (tenant_id, channel, created_at, id) WHERE status = 'queued' AND admitted_at IS NULL;
CREATE INDEX messages_dispatch ON messages (tenant_id, dispatch_id, status);
CREATE INDEX messages_sent ON messages (tenant_id, dispatch_id, sent_at) WHERE sent_at IS NOT NULL;
GRANT UPDATE (status, skip_reason, wait_reason, attempts, generation, admitted_at, provider_message_id, last_error, updated_at,
  sent_at, delivered_at, opened_at, clicked_at) ON messages TO scc_app;

CREATE TABLE message_attempts (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  id          uuid NOT NULL,
  message_id  uuid NOT NULL,
  attempt     integer NOT NULL,
  generation  integer NOT NULL,
  result      text NOT NULL CHECK (result IN ('success', 'retryable', 'permanent', 'systemic', 'deferred')),
  http_status integer NOT NULL DEFAULT 0,
  error       text NOT NULL DEFAULT '',
  duration_ms integer NOT NULL DEFAULT 0,
  at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  FOREIGN KEY (tenant_id, message_id) REFERENCES messages (tenant_id, id)
);
CREATE INDEX message_attempts_message ON message_attempts (tenant_id, message_id);

CREATE TABLE provider_events (
  tenant_id         uuid NOT NULL DEFAULT app.current_tenant(),
  provider_event_id text NOT NULL,
  message_id        uuid NOT NULL,
  status            text NOT NULL,
  at                timestamptz NOT NULL,
  received_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, provider_event_id),
  FOREIGN KEY (tenant_id, message_id) REFERENCES messages (tenant_id, id)
);

-- Opt-outs applied before every provider call.
CREATE TABLE suppressions (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  customer_id bigint NOT NULL,
  channel     text NOT NULL,
  reason      text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, customer_id, channel)
);

-- Global: tenants with messages waiting for the round-robin feeder (DECISIONS.md, 36).
CREATE TABLE delivery_backlog (
  channel        text NOT NULL,
  tenant_id      uuid NOT NULL,
  last_served_at timestamptz NOT NULL DEFAULT '-infinity',
  marked_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (channel, tenant_id)
);
GRANT UPDATE (last_served_at, marked_at) ON delivery_backlog TO scc_app;

-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['dispatches', 'messages', 'message_attempts', 'provider_events', 'suppressions'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE delivery_backlog, suppressions, provider_events, message_attempts, messages, dispatches;
