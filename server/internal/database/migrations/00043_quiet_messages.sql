-- +goose Up
-- What a connector brings to be read, and wakes no agent: in a group, what
-- people say to each other.
ALTER TABLE messages ADD COLUMN quiet boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE messages DROP COLUMN quiet;
