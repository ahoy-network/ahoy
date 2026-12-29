-- +goose Up
-- A machine is of a person, in every team of theirs: tenant_id is only the one
-- they signed in to.
DROP INDEX machines_user_idx;
CREATE INDEX machines_user_idx ON machines (user_id, created_at DESC);

-- So a session is in one workspace at most in all of the teams. Its id is
-- nothing without its credential, of which it has exactly one.
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_session_key;
CREATE UNIQUE INDEX agent_sessions_session_key ON agent_sessions (session_id, (COALESCE(machine_id, key_id, app_id)));

-- +goose Down
DELETE FROM agent_sessions; -- those of a machine may be in teams it would no longer serve
DROP INDEX agent_sessions_session_key;
ALTER TABLE agent_sessions ADD CONSTRAINT agent_sessions_session_key UNIQUE (tenant_id, session_id);
DROP INDEX machines_user_idx;
CREATE INDEX machines_user_idx ON machines (tenant_id, user_id, created_at DESC);
