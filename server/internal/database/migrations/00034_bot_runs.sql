-- +goose Up
-- The program that runs the bots of a team, on a machine of its own.
CREATE TABLE bot_runners (
    tenant_id  uuid PRIMARY KEY,
    id         uuid NOT NULL UNIQUE,
    added_by   uuid NOT NULL,
    name       text NOT NULL,
    hint       text NOT NULL,
    hash       bytea NOT NULL,
    created_at timestamptz NOT NULL,
    seen_at    timestamptz,
    version    text NOT NULL DEFAULT '',
    memory_mb  integer NOT NULL DEFAULT 0,
    cpus       integer NOT NULL DEFAULT 0
);

-- How each bot has to be, and what the runner last said of it.
CREATE TABLE bot_runs (
    workspace_id      uuid PRIMARY KEY REFERENCES workspaces (id) ON DELETE CASCADE,
    tenant_id         uuid NOT NULL,
    is_on             boolean NOT NULL,
    restarts          bigint NOT NULL,
    wipes             bigint NOT NULL,
    key_ids           uuid[] NOT NULL, -- of its environments, in their order
    updated_at        timestamptz NOT NULL,
    reported_state    text NOT NULL DEFAULT '',
    reported_detail   text NOT NULL DEFAULT '',
    reported_serving  boolean NOT NULL DEFAULT false,
    reported_up       integer NOT NULL DEFAULT 0,
    reported_revision bigint NOT NULL DEFAULT 0,
    reported_restarts bigint NOT NULL DEFAULT 0,
    reported_wipes    bigint NOT NULL DEFAULT 0,
    reported_at       timestamptz
);
CREATE INDEX bot_runs_tenant ON bot_runs (tenant_id, workspace_id);

-- +goose Down
DROP TABLE bot_runs;
DROP TABLE bot_runners;
