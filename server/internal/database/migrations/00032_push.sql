-- +goose Up
-- The browsers where people get notices, the notices on their way and what each
-- person wants to be told of. A device is of a person: tenant_id is only the
-- team it was turned on from.
CREATE TABLE push_devices (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL,
    user_id       uuid        NOT NULL,
    session_id    uuid,
    name          text        NOT NULL,
    endpoint_hash bytea       NOT NULL UNIQUE,
    address       bytea       NOT NULL, -- sealed
    created_at    timestamptz NOT NULL,
    seen_at       timestamptz NOT NULL
);
CREATE INDEX push_devices_user_idx ON push_devices (user_id, seen_at DESC);

CREATE TABLE push_notices (
    id         uuid        PRIMARY KEY,
    tenant_id  uuid        NOT NULL,
    device_id  uuid        NOT NULL REFERENCES push_devices (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL,
    kind       text        NOT NULL,
    room_id    uuid        NOT NULL,
    subject    text        NOT NULL,
    created_at timestamptz NOT NULL,
    due_at     timestamptz NOT NULL,
    attempts   integer     NOT NULL DEFAULT 0,
    UNIQUE (device_id, subject)
);
CREATE INDEX push_notices_due_idx ON push_notices (due_at);

CREATE TABLE push_preferences (
    tenant_id uuid    NOT NULL,
    user_id   uuid    NOT NULL,
    direct    boolean NOT NULL,
    mentions  boolean NOT NULL,
    waiting   boolean NOT NULL,
    PRIMARY KEY (tenant_id, user_id)
);

-- +goose Down
DROP TABLE push_preferences;
DROP TABLE push_notices;
DROP TABLE push_devices;
