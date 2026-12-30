-- +goose Up
-- What runs on the machines of a team is a bot or a connector, so workspace_id
-- is the id of its workspace or of its source.
ALTER TABLE bot_packages DROP CONSTRAINT bot_packages_workspace_id_fkey;
ALTER TABLE bot_setups DROP CONSTRAINT bot_setups_workspace_id_fkey;
ALTER TABLE bot_runs DROP CONSTRAINT bot_runs_workspace_id_fkey;

-- +goose Down
DELETE FROM bot_runs r WHERE NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = r.workspace_id);
DELETE FROM bot_packages p WHERE p.workspace_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = p.workspace_id);
ALTER TABLE bot_packages ADD CONSTRAINT bot_packages_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE;
ALTER TABLE bot_setups ADD CONSTRAINT bot_setups_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE;
ALTER TABLE bot_runs ADD CONSTRAINT bot_runs_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE;
