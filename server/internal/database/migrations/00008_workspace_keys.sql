-- +goose Up
-- The keys an agent connects with. Only the hash of the secret is stored. The
-- key goes with its workspace; revoking keeps the row.
CREATE TABLE workspace_keys (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    workspace_id uuid        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    owner_id     uuid        NOT NULL,
    name         text        NOT NULL,
    hint         text        NOT NULL,
    secret_hash  bytea       NOT NULL,
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    revoked_at   timestamptz,
    CONSTRAINT workspace_keys_hash_key UNIQUE (tenant_id, secret_hash)
);
CREATE INDEX workspace_keys_workspace_idx ON workspace_keys (tenant_id, workspace_id, created_at DESC);

-- +goose Down
DROP TABLE workspace_keys;
