-- +goose Up
-- The MCP servers that the bots of a team may be given, as their server.json described them.
CREATE TABLE bot_tools (
    id        uuid        PRIMARY KEY,
    tenant_id uuid        NOT NULL,
    name      text        NOT NULL, -- the one it has in the registry
    title     text        NOT NULL,
    about     text        NOT NULL,
    address   text        NOT NULL,
    headers   jsonb       NOT NULL,
    asks      jsonb       NOT NULL,
    reviewed  boolean     NOT NULL, -- it came with Ahoy
    sign_in   text        NOT NULL, -- how people sign in to it: open, app, or empty
    sign_in_at text       NOT NULL, -- the host where they do
    app       bytea,                -- what Ahoy is there, sealed, when an administrator registered it
    added_by  uuid        NOT NULL,
    added_at  timestamptz NOT NULL
);
CREATE UNIQUE INDEX bot_tools_name_key ON bot_tools (tenant_id, name);

-- Which ones each bot has, with its access.
CREATE TABLE bot_tool_connections (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    tool_id      uuid        NOT NULL REFERENCES bot_tools (id) ON DELETE CASCADE,
    tenant_id    uuid        NOT NULL,
    sealed       bytea       NOT NULL, -- what it was given, with AHOY_SESSION_SECRET
    key_by       uuid,                 -- who wrote its secrets, or signed in
    state        text        NOT NULL, -- how it went the last time, empty until the bot tries
    tools        integer     NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, tool_id)
);
CREATE INDEX bot_tool_connections_tool_idx ON bot_tool_connections (tool_id);

-- +goose Down
DROP TABLE bot_tool_connections;
DROP TABLE bot_tools;
