-- +goose Up
-- The systems that send notices to a room. Only the hash of the address is stored.
CREATE TABLE notice_sources (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    room_id      uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    name         text        NOT NULL,
    hint         text        NOT NULL,
    secret_hash  bytea       NOT NULL,
    created_by   uuid        NOT NULL,
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    used         integer     NOT NULL DEFAULT 0, -- times in the minute of last_used_at
    CONSTRAINT notice_sources_hash_key UNIQUE (tenant_id, secret_hash)
);
CREATE INDEX notice_sources_room_idx ON notice_sources (room_id, created_at DESC, id);

-- Messages a person left written for later.
CREATE TABLE schedules (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL,
    room_id       uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    user_id       uuid        NOT NULL,
    body          text        NOT NULL,
    zone          text        NOT NULL,
    clock         text        NOT NULL, -- 09:30, in the zone
    day           text        NOT NULL, -- 2026-01-31 when it is sent once
    weekdays      smallint[]  NOT NULL, -- 0 is Sunday; empty when it is sent once
    next_at       timestamptz NOT NULL,
    claimed_until timestamptz,          -- one replica is sending it
    stopped_at    timestamptz,
    created_at    timestamptz NOT NULL
);
CREATE INDEX schedules_room_idx ON schedules (room_id, user_id, next_at, id);
CREATE INDEX schedules_due_idx ON schedules (next_at) WHERE stopped_at IS NULL;

-- +goose Down
DROP TABLE schedules;
DROP TABLE notice_sources;
