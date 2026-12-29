-- +goose Up
-- The apps a person signed in from, such as Claude: one row per app. The token
-- is iamkit's and is never stored. Disconnecting keeps the row: iamkit goes on
-- renewing the tokens of the sign-ins before it, on any device, and only those
-- after sign_in_after count, also once the app is connected again.
CREATE TABLE connected_apps (
    id              uuid        PRIMARY KEY,
    tenant_id       uuid        NOT NULL,
    user_id         uuid        NOT NULL,
    client          text        NOT NULL,
    name            text        NOT NULL,
    connected_at    timestamptz NOT NULL,
    last_used_at    timestamptz NOT NULL,
    disconnected_at timestamptz,
    sign_in_after   timestamptz,
    CONSTRAINT connected_apps_client_key UNIQUE (tenant_id, user_id, client)
);

ALTER TABLE agent_sessions ADD COLUMN app_id uuid;
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_credential_check;
ALTER TABLE agent_sessions ADD CONSTRAINT agent_sessions_credential_check CHECK (num_nonnulls(machine_id, key_id, app_id) = 1);

-- +goose Down
DELETE FROM agent_sessions WHERE app_id IS NOT NULL;
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_credential_check;
ALTER TABLE agent_sessions DROP COLUMN app_id;
ALTER TABLE agent_sessions ADD CONSTRAINT agent_sessions_credential_check CHECK ((machine_id IS NULL) <> (key_id IS NULL));
DROP TABLE connected_apps;
