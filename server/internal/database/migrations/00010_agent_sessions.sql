-- +goose Up
-- The open session that speaks as each workspace: one per workspace, and each
-- in one workspace. It was opened with a machine or with a workspace key.
CREATE TABLE agent_sessions (
    tenant_id    uuid        NOT NULL,
    workspace_id uuid        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    owner_id     uuid        NOT NULL,
    session_id   uuid        NOT NULL,
    machine_id   uuid,
    key_id       uuid,
    tool         text        NOT NULL,
    attached_at  timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, workspace_id),
    CONSTRAINT agent_sessions_session_key UNIQUE (tenant_id, session_id),
    CONSTRAINT agent_sessions_credential_check CHECK ((machine_id IS NULL) <> (key_id IS NULL))
);
CREATE INDEX agent_sessions_owner_idx ON agent_sessions (tenant_id, owner_id);

-- +goose Down
DROP TABLE agent_sessions;
