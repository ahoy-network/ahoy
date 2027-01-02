-- What a person sends to their own agent may join what it is doing, instead of
-- waiting until it ends.

-- +goose Up
ALTER TABLE messages ADD COLUMN steer boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE messages DROP COLUMN steer;
