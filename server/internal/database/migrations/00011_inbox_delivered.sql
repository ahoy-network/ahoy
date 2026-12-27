-- +goose Up
ALTER TABLE inbox_items ADD COLUMN delivered_at timestamptz; -- when the agent heard of it
CREATE INDEX inbox_items_waking_idx ON inbox_items (tenant_id, workspace_id)
    WHERE state = 'pending' AND hold = '' AND delivered_at IS NULL;

-- +goose Down
DROP INDEX inbox_items_waking_idx;
ALTER TABLE inbox_items DROP COLUMN delivered_at;
