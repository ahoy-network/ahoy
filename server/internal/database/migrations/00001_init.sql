-- +goose Up
-- Every table has tenant_id from day one. Community runs a single tenant;
-- ahoy-cloud brings many. No FK: the tenant registry belongs to the edition.

CREATE TABLE workspaces (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    owner_id    uuid        NOT NULL,
    handle      text        NOT NULL,
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    visibility  text        NOT NULL DEFAULT 'private'
                CHECK (visibility IN ('private', 'contacts', 'public')),
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    UNIQUE (tenant_id, owner_id, handle)
);
CREATE INDEX workspaces_owner_idx ON workspaces (tenant_id, owner_id, created_at DESC);

-- Browser (BFF) sessions. The cookie holds a random token; only its SHA-256
-- is stored. Provider tokens are sealed (AES-GCM) before they get here.
CREATE TABLE auth_sessions (
    id                uuid        PRIMARY KEY,
    tenant_id         uuid        NOT NULL,
    user_id           uuid        NOT NULL,
    organization_id   uuid        NOT NULL,
    token_hash        bytea       NOT NULL UNIQUE,
    email             text        NOT NULL DEFAULT '',
    name              text        NOT NULL DEFAULT '',
    access_token      bytea       NOT NULL,
    refresh_token     bytea       NOT NULL,
    id_token          bytea       NOT NULL,
    access_expires_at timestamptz NOT NULL,
    expires_at        timestamptz NOT NULL,
    created_at        timestamptz NOT NULL
);
CREATE INDEX auth_sessions_user_idx ON auth_sessions (tenant_id, user_id);
CREATE INDEX auth_sessions_expiry_idx ON auth_sessions (expires_at);

-- The iamkit objects Ahoy provisioned (environment, application, resource,
-- OAuth client...), so restarts do not need the management key again.
CREATE TABLE iam_provisioning (
    tenant_id  uuid        PRIMARY KEY,
    result     jsonb       NOT NULL,
    updated_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE iam_provisioning;
DROP TABLE auth_sessions;
DROP TABLE workspaces;
