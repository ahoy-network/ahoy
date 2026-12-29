-- +goose Up
-- The zip a bot comes in. It belongs to who uploaded it until it is installed.
CREATE TABLE bot_packages (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    uploaded_by  uuid        NOT NULL,
    size         bigint      NOT NULL,
    received     bigint      NOT NULL,
    manifest     jsonb,                 -- what its bot.yaml declares, once it is complete
    workspace_id uuid        REFERENCES workspaces (id) ON DELETE CASCADE, -- null until it is installed
    created_at   timestamptz NOT NULL
);
CREATE INDEX bot_packages_uploaded_idx ON bot_packages (tenant_id, uploaded_by) WHERE workspace_id IS NULL;
CREATE INDEX bot_packages_workspace_idx ON bot_packages (workspace_id) WHERE workspace_id IS NOT NULL;

CREATE TABLE bot_package_parts (
    package_id uuid   NOT NULL REFERENCES bot_packages (id) ON DELETE CASCADE,
    tenant_id  uuid   NOT NULL,
    start      bigint NOT NULL,
    data       bytea  NOT NULL,
    PRIMARY KEY (package_id, start)
);
-- A zip is compressed already.
ALTER TABLE bot_package_parts ALTER COLUMN data SET STORAGE EXTERNAL;

-- What the person in charge of a bot chose. What they did not is not here.
CREATE TABLE bot_setups (
    workspace_id  uuid        PRIMARY KEY REFERENCES workspaces (id) ON DELETE CASCADE,
    tenant_id     uuid        NOT NULL,
    package_id    uuid        NOT NULL REFERENCES bot_packages (id) ON DELETE CASCADE,
    chosen        jsonb       NOT NULL,
    conversations integer     NOT NULL, -- 0 follows the package
    environments  integer     NOT NULL, -- 0 follows the package
    published     jsonb       NOT NULL, -- the public pages that are on
    revision      bigint      NOT NULL,
    updated_at    timestamptz NOT NULL
);
CREATE INDEX bot_setups_package_idx ON bot_setups (package_id);

CREATE TABLE bot_secrets (
    workspace_id uuid  NOT NULL REFERENCES bot_setups (workspace_id) ON DELETE CASCADE,
    tenant_id    uuid  NOT NULL,
    setting      text  NOT NULL,
    sealed       bytea NOT NULL,
    written_by   uuid  NOT NULL,
    PRIMARY KEY (workspace_id, setting)
);

-- +goose Down
DROP TABLE bot_secrets;
DROP TABLE bot_setups;
DROP TABLE bot_package_parts;
DROP TABLE bot_packages;
