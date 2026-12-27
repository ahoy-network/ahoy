-- +goose Up
-- Transactional outbox: a domain stores its event in the same transaction as
-- its write; each subscriber then gets its own delivery, retried on its own.
-- A NULL actor_user_id is the system; actor_workspace_id is set for agents.
CREATE TABLE outbox (
    id                 uuid        PRIMARY KEY,
    seq                bigint      GENERATED ALWAYS AS IDENTITY,
    tenant_id          uuid        NOT NULL,
    actor_tenant_id    uuid,
    actor_user_id      uuid,
    actor_workspace_id uuid,
    type               text        NOT NULL,
    version            int         NOT NULL,
    subject_kind       text        NOT NULL,
    subject_id         text        NOT NULL,
    summary            text        NOT NULL,
    payload            jsonb       NOT NULL,
    occurred_at        timestamptz NOT NULL
);
CREATE INDEX outbox_occurred_idx ON outbox (occurred_at);

CREATE TABLE outbox_deliveries (
    event_id   uuid        NOT NULL REFERENCES outbox (id) ON DELETE CASCADE,
    tenant_id  uuid        NOT NULL,
    subscriber text        NOT NULL,
    status     text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'dead')),
    attempts   int         NOT NULL DEFAULT 0,
    next_at    timestamptz NOT NULL DEFAULT now(),
    last_error text        NOT NULL DEFAULT '',
    PRIMARY KEY (event_id, subscriber)
);
CREATE INDEX outbox_deliveries_due_idx ON outbox_deliveries (subscriber, next_at) WHERE status = 'pending';

-- Append-only log of every event. id is the event's, so a redelivery is a
-- no-op. No payload: rows live forever and payloads may hold personal data.
CREATE TABLE audit_events (
    id                 uuid        PRIMARY KEY,
    tenant_id          uuid        NOT NULL,
    actor_tenant_id    uuid,
    actor_user_id      uuid,
    actor_workspace_id uuid,
    action             text        NOT NULL,
    subject_kind       text        NOT NULL,
    subject_id         text        NOT NULL,
    summary            text        NOT NULL,
    occurred_at        timestamptz NOT NULL
);
CREATE INDEX audit_events_tenant_idx ON audit_events (tenant_id, occurred_at DESC, id);
CREATE INDEX audit_events_subject_idx ON audit_events (tenant_id, subject_kind, subject_id, occurred_at DESC);

-- +goose StatementBegin
CREATE FUNCTION audit_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_events is append-only';
END $$;
-- +goose StatementEnd
CREATE TRIGGER audit_events_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON audit_events
    FOR EACH STATEMENT EXECUTE FUNCTION audit_events_append_only();

-- The team directory, filled from sign-ins. name and email belong to the
-- identity provider; the handle is Ahoy's.
CREATE TABLE people (
    tenant_id       uuid        NOT NULL,
    user_id         uuid        NOT NULL,
    organization_id uuid        NOT NULL,
    handle          text        NOT NULL,
    name            text        NOT NULL,
    email           text        NOT NULL,
    created_at      timestamptz NOT NULL,
    last_seen_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, user_id),
    CONSTRAINT people_handle_key UNIQUE (tenant_id, handle)
);

-- Provisioning results now record the registered catalog. Results stored
-- before that all come from the first one.
UPDATE iam_provisioning SET result = result || '{"grants": {
    "owner":    ["ahoy:admin:access", "ahoy:context:write", "ahoy:message:send", "ahoy:room:admin", "ahoy:room:read", "ahoy:room:write", "ahoy:workspace:read", "ahoy:workspace:write"],
    "admin":    ["ahoy:admin:access", "ahoy:context:write", "ahoy:message:send", "ahoy:room:admin", "ahoy:room:read", "ahoy:room:write", "ahoy:workspace:read", "ahoy:workspace:write"],
    "member":   ["ahoy:context:write", "ahoy:message:send", "ahoy:room:read", "ahoy:room:write", "ahoy:workspace:read", "ahoy:workspace:write"],
    "observer": ["ahoy:room:read", "ahoy:workspace:read"]
}}'::jsonb;

-- +goose Down
UPDATE iam_provisioning SET result = result - 'grants';
DROP TABLE people;
DROP TABLE audit_events;
DROP FUNCTION audit_events_append_only();
DROP TABLE outbox_deliveries;
DROP TABLE outbox;
