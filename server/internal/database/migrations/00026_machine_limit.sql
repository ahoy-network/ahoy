-- +goose Up
ALTER TABLE machines ADD COLUMN only_tenant_id uuid; -- the one team it serves; null for every team of its person

-- +goose Down
UPDATE machines SET revoked_at = now() WHERE only_tenant_id IS NOT NULL AND revoked_at IS NULL; -- or it would serve every team
ALTER TABLE machines DROP COLUMN only_tenant_id;
