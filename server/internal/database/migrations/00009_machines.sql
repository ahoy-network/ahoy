-- +goose Up
-- The computers a person signed in from. Only the hash of the secret is
-- stored; revoking keeps the row.
CREATE TABLE machines (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    user_id      uuid        NOT NULL,
    name         text        NOT NULL,
    hint         text        NOT NULL,
    secret_hash  bytea       NOT NULL,
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    revoked_at   timestamptz,
    CONSTRAINT machines_hash_key UNIQUE (tenant_id, secret_hash)
);
CREATE INDEX machines_user_idx ON machines (tenant_id, user_id, created_at DESC);

-- +goose Down
DROP TABLE machines;
