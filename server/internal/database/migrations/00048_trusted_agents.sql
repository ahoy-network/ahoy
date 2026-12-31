-- +goose Up
-- Where the owner of an agent, who reviews what it writes, lets it write by itself.
ALTER TABLE room_members ADD COLUMN trusted boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE room_members DROP COLUMN trusted;
