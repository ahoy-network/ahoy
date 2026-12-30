-- +goose Up
-- A hook has an address where anything can be posted. An app shows a key, says
-- who wrote each message, and takes the answers.
ALTER TABLE notice_sources
    ADD COLUMN kind    text NOT NULL DEFAULT 'hook' CHECK (kind IN ('hook', 'app')),
    ADD COLUMN seen_at timestamptz; -- when an app last asked for what to send

-- Which message began each thread of a source, by the name the source gives it.
CREATE TABLE notice_threads (
    tenant_id    uuid        NOT NULL,
    source_id    uuid        NOT NULL REFERENCES notice_sources (id) ON DELETE CASCADE,
    name         text        NOT NULL,
    opener       text        NOT NULL, -- the client key of the message that begins it
    message_id   uuid,                 -- empty while that message is being posted
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    used         integer     NOT NULL DEFAULT 0, -- times in the minute of last_used_at
    PRIMARY KEY (source_id, name)
);
CREATE INDEX notice_threads_message_idx ON notice_threads (tenant_id, message_id);

-- What an app has to send outside. A row goes once it is known what became of it.
CREATE TABLE notice_outbox (
    message_id  uuid        PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
    tenant_id   uuid        NOT NULL,
    source_id   uuid        NOT NULL REFERENCES notice_sources (id) ON DELETE CASCADE,
    thread      text        NOT NULL,
    position    bigint      NOT NULL, -- of the message in its room
    taken_until timestamptz           -- the app has it, and may still say that it was sent
);
CREATE INDEX notice_outbox_source_idx ON notice_outbox (source_id, thread, position);

-- outsider is who wrote it outside of Ahoy, outsider_id how the source tells them
-- from others, source_id that source, and ours that they are of the team.
-- outside is who is at the other end of the thread, and delivery what became of
-- a message sent to them.
ALTER TABLE messages
    ADD COLUMN outsider       text    NOT NULL DEFAULT '',
    ADD COLUMN outsider_id    text    NOT NULL DEFAULT '',
    ADD COLUMN source_id      uuid,
    ADD COLUMN ours           boolean NOT NULL DEFAULT false,
    ADD COLUMN outside        text    NOT NULL DEFAULT '',
    ADD COLUMN delivery       text    NOT NULL DEFAULT '' CHECK (delivery IN ('', 'waiting', 'sent', 'failed')),
    ADD COLUMN delivery_error text    NOT NULL DEFAULT '';
ALTER TABLE drafts ADD COLUMN to_outside boolean NOT NULL DEFAULT false;

-- What an app can do for an agent, as it says itself, and the agents that may.
ALTER TABLE notice_sources ADD COLUMN tools json NOT NULL DEFAULT '[]';
CREATE TABLE notice_agents (
    source_id    uuid        NOT NULL REFERENCES notice_sources (id) ON DELETE CASCADE,
    workspace_id uuid        NOT NULL,
    tenant_id    uuid        NOT NULL,
    owner_id     uuid        NOT NULL,
    grants       jsonb       NOT NULL, -- by the name of the tool: free or ask; none, and it is only told
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (source_id, workspace_id)
);
CREATE INDEX notice_agents_workspace_idx ON notice_agents (tenant_id, workspace_id);

-- What agents asked an app to do. An app is given each one once.
CREATE TABLE notice_calls (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    source_id    uuid        NOT NULL REFERENCES notice_sources (id) ON DELETE CASCADE,
    room_id      uuid        NOT NULL,
    message_id   uuid,                 -- the one the agent attends to, if any
    thread       text        NOT NULL, -- as the app calls it, when it is one of its own
    workspace_id uuid        NOT NULL,
    owner_id     uuid        NOT NULL,
    client_key   text        NOT NULL,
    tool         text        NOT NULL,
    arguments    json        NOT NULL,
    customer_via  uuid,        -- who is attended to, and through which source
    customer_id   text        NOT NULL,
    customer_name text        NOT NULL,
    state        text        NOT NULL CHECK (state IN ('asked', 'queued', 'taken', 'done', 'failed', 'unknown', 'refused')),
    result       text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,
    UNIQUE (tenant_id, workspace_id, client_key)
);
CREATE INDEX notice_calls_source_idx ON notice_calls (source_id, state, created_at);
CREATE INDEX notice_calls_owner_idx ON notice_calls (tenant_id, owner_id, state);

-- +goose Down
DROP TABLE notice_calls;
DROP TABLE notice_agents;
ALTER TABLE drafts DROP COLUMN to_outside;
ALTER TABLE messages DROP COLUMN outsider, DROP COLUMN outsider_id, DROP COLUMN source_id, DROP COLUMN ours, DROP COLUMN outside, DROP COLUMN delivery, DROP COLUMN delivery_error;
DROP TABLE notice_outbox;
DROP TABLE notice_threads;
ALTER TABLE notice_sources DROP COLUMN kind, DROP COLUMN seen_at, DROP COLUMN tools;
