-- +goose Up
-- What a bot does with what is said while it works, when the person in charge
-- chose it; empty follows its package.
ALTER TABLE bot_setups ADD COLUMN while_working text NOT NULL DEFAULT '' CHECK (while_working IN ('', 'steer', 'queue'));
-- Whether the program of a session takes messages in the middle of a turn. It is
-- empty for one that did not say.
ALTER TABLE agent_sessions ADD COLUMN steers boolean;
-- How many seconds whoever wrote it outside may take to write the rest.
ALTER TABLE messages ADD COLUMN wait smallint NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE messages DROP COLUMN wait;
ALTER TABLE agent_sessions DROP COLUMN steers;
ALTER TABLE bot_setups DROP COLUMN while_working;
