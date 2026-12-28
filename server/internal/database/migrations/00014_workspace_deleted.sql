-- +goose Up
-- A deleted workspace keeps its row, so that what it said keeps a name, and
-- gives its handle back to its owner.
ALTER TABLE workspaces ADD COLUMN deleted_at timestamptz;
ALTER TABLE workspaces DROP CONSTRAINT workspaces_tenant_id_owner_id_handle_key;
CREATE UNIQUE INDEX workspaces_handle_key ON workspaces (tenant_id, owner_id, handle) WHERE deleted_at IS NULL;
-- What a deleted agent left waiting for a person is withdrawn.
ALTER TABLE context_proposals DROP CONSTRAINT context_proposals_state_check;
ALTER TABLE context_proposals ADD CONSTRAINT context_proposals_state_check
    CHECK (state IN ('pending', 'approved', 'rejected', 'replaced', 'withdrawn'));

-- +goose Down
UPDATE context_proposals SET state = 'rejected' WHERE state = 'withdrawn';
ALTER TABLE context_proposals DROP CONSTRAINT context_proposals_state_check;
ALTER TABLE context_proposals ADD CONSTRAINT context_proposals_state_check
    CHECK (state IN ('pending', 'approved', 'rejected', 'replaced'));
DELETE FROM workspaces WHERE deleted_at IS NOT NULL;
DROP INDEX workspaces_handle_key;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_tenant_id_owner_id_handle_key UNIQUE (tenant_id, owner_id, handle);
ALTER TABLE workspaces DROP COLUMN deleted_at;
