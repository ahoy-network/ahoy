-- +goose Up

-- What each bot may do with each tool. The ones from before stay as they were,
-- and say so; any other is written with its mode.
ALTER TABLE bot_tool_connections
    ADD COLUMN mode       text  NOT NULL DEFAULT 'free',
    ADD COLUMN exceptions jsonb NOT NULL DEFAULT '{}', -- how it may use some actions, by name
    ADD COLUMN actions    jsonb NOT NULL DEFAULT '[]'; -- what the bot found that it can do
ALTER TABLE bot_tool_connections ALTER COLUMN mode DROP DEFAULT;

-- What bots ask to do. A row goes once it is over.
CREATE TABLE bot_tool_calls (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    workspace_id uuid        NOT NULL,
    tool_id      uuid        NOT NULL,
    owner_id     uuid        NOT NULL, -- who decides
    room_id      uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    message_id   uuid        NOT NULL,
    thread_id    uuid,
    action       text        NOT NULL,
    arguments    text        NOT NULL, -- as they are approved and used, to the letter
    state        text        NOT NULL,
    reason       text        NOT NULL,
    created_at   timestamptz NOT NULL,
    started_at   timestamptz, -- when the bot took it
    FOREIGN KEY (workspace_id, tool_id) REFERENCES bot_tool_connections (workspace_id, tool_id) ON DELETE CASCADE
);
CREATE INDEX bot_tool_calls_owner_idx ON bot_tool_calls (tenant_id, owner_id);
CREATE INDEX bot_tool_calls_bot_idx ON bot_tool_calls (workspace_id, tool_id);
CREATE INDEX bot_tool_calls_room_idx ON bot_tool_calls (room_id);

-- +goose Down
DROP TABLE bot_tool_calls;
ALTER TABLE bot_tool_connections DROP COLUMN mode, DROP COLUMN exceptions, DROP COLUMN actions;
