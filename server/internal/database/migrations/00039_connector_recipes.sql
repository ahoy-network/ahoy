-- +goose Up
-- How a hook reads what comes to its address: a recipe that comes with Ahoy, by
-- its id, or the text of another; the events that were chosen; and the key with
-- which the service signs, sealed.
ALTER TABLE notice_sources
    ADD COLUMN recipe_known text   NOT NULL DEFAULT '',
    ADD COLUMN recipe_own   text   NOT NULL DEFAULT '',
    ADD COLUMN events       text[] NOT NULL DEFAULT '{}',
    ADD COLUMN sign_key     bytea;

-- +goose Down
ALTER TABLE notice_sources DROP COLUMN recipe_known, DROP COLUMN recipe_own, DROP COLUMN events, DROP COLUMN sign_key;
