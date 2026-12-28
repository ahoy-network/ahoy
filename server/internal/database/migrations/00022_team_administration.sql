-- +goose Up
-- A deleted team keeps its row, so that its address is never someone else's.
ALTER TABLE teams ADD COLUMN deleted_at timestamptz;

-- A token says what its owner could do when it was issued. After this moment
-- the identity provider is asked instead, until those tokens have expired.
ALTER TABLE team_members ADD COLUMN role_changed_at timestamptz;

-- Whoever left keeps their profile, so that what they said has a name, and
-- their agents, in case they return. Neither is offered to the team meanwhile.
ALTER TABLE people ADD COLUMN away boolean NOT NULL DEFAULT false;
ALTER TABLE workspaces ADD COLUMN owner_away boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE workspaces DROP COLUMN owner_away;
ALTER TABLE people DROP COLUMN away;
ALTER TABLE team_members DROP COLUMN role_changed_at;
ALTER TABLE teams DROP COLUMN deleted_at;
