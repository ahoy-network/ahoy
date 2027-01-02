-- +goose Up
-- How the person in charge and a bot share a page that only one can use, when
-- the person chose it; zero and null follow the package.
ALTER TABLE bot_setups
    ADD COLUMN turn_minutes smallint NOT NULL DEFAULT 0 CHECK (turn_minutes BETWEEN 0 AND 60),
    ADD COLUMN bot_can_ask boolean;

-- Who has each environment of a bot. One that nobody ever took has no row.
CREATE TABLE bot_turns (
    tenant_id    uuid        NOT NULL,
    workspace_id uuid        NOT NULL,
    place        smallint    NOT NULL CHECK (place > 0),
    owner_id     uuid        NOT NULL,
    state        text        NOT NULL,
    run          text        NOT NULL, -- the process of the bot that stopped
    minutes      smallint    NOT NULL,
    until        timestamptz,          -- when the state ends by itself
    ended        text        NOT NULL, -- how the last one of the person did
    note         text        NOT NULL,
    revision     bigint      NOT NULL,
    PRIMARY KEY (workspace_id, place)
);
CREATE INDEX bot_turns_tenant_idx ON bot_turns (tenant_id);

-- What bots need a person to do. A row goes once the bot went on.
CREATE TABLE bot_asks (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    workspace_id uuid        NOT NULL,
    place        smallint    NOT NULL,
    owner_id     uuid        NOT NULL,
    room_id      uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    message_id   uuid        NOT NULL,
    thread_id    uuid,
    body         text        NOT NULL,
    answer       text        NOT NULL,
    note         text        NOT NULL,
    created_at   timestamptz NOT NULL
);
CREATE INDEX bot_asks_owner_idx ON bot_asks (tenant_id, owner_id);
CREATE INDEX bot_asks_bot_idx ON bot_asks (workspace_id);
CREATE INDEX bot_asks_room_idx ON bot_asks (room_id);

-- +goose Down
DROP TABLE bot_asks;
DROP TABLE bot_turns;
ALTER TABLE bot_setups DROP COLUMN turn_minutes, DROP COLUMN bot_can_ask;
