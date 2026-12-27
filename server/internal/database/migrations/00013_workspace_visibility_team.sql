-- +goose Up
-- A workspace may be visible to the whole team of its owner.
ALTER TABLE workspaces DROP CONSTRAINT workspaces_visibility_check;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_visibility_check
    CHECK (visibility IN ('private', 'team', 'contacts', 'public'));

-- +goose Down
UPDATE workspaces SET visibility = 'private' WHERE visibility = 'team';
ALTER TABLE workspaces DROP CONSTRAINT workspaces_visibility_check;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_visibility_check
    CHECK (visibility IN ('private', 'contacts', 'public'));
