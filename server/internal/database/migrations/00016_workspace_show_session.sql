-- +goose Up
ALTER TABLE workspaces ADD COLUMN show_session boolean NOT NULL DEFAULT true; -- its owner may look at it from the web

-- +goose Down
ALTER TABLE workspaces DROP COLUMN show_session;
