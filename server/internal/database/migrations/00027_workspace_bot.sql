-- +goose Up
ALTER TABLE workspaces ADD COLUMN bot boolean NOT NULL DEFAULT false; -- a program of its own, not the tool of its owner

-- +goose Down
ALTER TABLE workspaces DROP COLUMN bot;
