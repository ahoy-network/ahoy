-- +goose Up
-- When each person last had Ahoy in front of them, which last_seen_at, their last sign-in, does not say. It is not known
-- until they open it again, nor while they hide it.
ALTER TABLE people
    ADD COLUMN here_at        timestamptz,
    ADD COLUMN hides_presence boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE people
    DROP COLUMN here_at,
    DROP COLUMN hides_presence;
