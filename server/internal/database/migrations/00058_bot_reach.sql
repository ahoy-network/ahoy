-- +goose Up
-- Where a bot may read and write, besides the conversation where it is spoken
-- to, and what it has while it attends to someone who writes through a
-- connector. An agent of a person has the columns and no such limits.
ALTER TABLE workspaces ADD COLUMN reads text NOT NULL DEFAULT 'here' CHECK (reads IN ('here', 'channels', 'all'));
ALTER TABLE workspaces ADD COLUMN writes text NOT NULL DEFAULT 'here' CHECK (writes IN ('here', 'channels', 'all'));
ALTER TABLE workspaces ADD COLUMN outside text NOT NULL DEFAULT 'thread' CHECK (outside IN ('thread', 'team'));

-- +goose Down
ALTER TABLE workspaces DROP COLUMN outside;
ALTER TABLE workspaces DROP COLUMN writes;
ALTER TABLE workspaces DROP COLUMN reads;
