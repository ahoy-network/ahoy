-- +goose Up
-- What calls a person, wherever it was said.
CREATE INDEX message_mentions_person_idx ON message_mentions (user_id, message_id) WHERE workspace_id IS NULL;

-- +goose Down
DROP INDEX message_mentions_person_idx;
