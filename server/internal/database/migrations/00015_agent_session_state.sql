-- +goose Up
ALTER TABLE agent_sessions ADD COLUMN state text NOT NULL DEFAULT '' -- '' when the agent does not say
    CONSTRAINT agent_sessions_state_check CHECK (state IN ('', 'working', 'waiting', 'idle'));

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN state;
