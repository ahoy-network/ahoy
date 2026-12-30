-- +goose Up
-- The people and the bots of a team are called by one name, @ann or @helper, so
-- no two of them may have the same. The agents of people are @ann/laptop and
-- are not here.
CREATE TABLE handles (
    tenant_id uuid NOT NULL,
    handle    text NOT NULL,
    PRIMARY KEY (tenant_id, handle)
);
INSERT INTO handles (tenant_id, handle) SELECT tenant_id, handle FROM people;

-- Whoever is in charge of @helper may have an agent @ann/helper too.
DROP INDEX workspaces_handle_key;
CREATE UNIQUE INDEX workspaces_handle_key ON workspaces (tenant_id, owner_id, handle) WHERE deleted_at IS NULL AND NOT bot;

-- A bot whose name is taken gets the next free one: helper-2. The scheduled
-- messages that mention it say its new name.
-- +goose StatementBegin
DO $$
DECLARE
    b    record;
    free text;
    n    int;
BEGIN
    FOR b IN SELECT w.id, w.tenant_id, w.handle, p.handle AS owner FROM workspaces w LEFT JOIN people p ON p.tenant_id = w.tenant_id AND p.user_id = w.owner_id
        WHERE w.bot AND w.deleted_at IS NULL ORDER BY w.created_at, w.id LOOP
        free := b.handle;
        n := 1;
        WHILE EXISTS (SELECT 1 FROM handles h WHERE h.tenant_id = b.tenant_id AND h.handle = free) LOOP
            n := n + 1;
            free := rtrim(left(b.handle, 39 - length(n::text)), '-') || '-' || n;
        END LOOP;
        INSERT INTO handles (tenant_id, handle) VALUES (b.tenant_id, free);
        UPDATE workspaces SET handle = free WHERE id = b.id AND handle <> free;
        UPDATE schedules SET body = regexp_replace(body, '(^|[^a-z0-9_@/.-])@' || b.owner || '/' || b.handle || '(?![a-z0-9/-])', '\1@' || free, 'gi')
            WHERE tenant_id = b.tenant_id AND body ILIKE '%@' || b.owner || '/' || b.handle || '%';
    END LOOP;
END $$;
-- +goose StatementEnd
CREATE UNIQUE INDEX workspaces_bot_handle_key ON workspaces (tenant_id, handle) WHERE deleted_at IS NULL AND bot;

-- The last change of the person in charge that the bot was renewed for.
ALTER TABLE bot_runs ADD COLUMN handed_over_at timestamptz;

-- +goose Down
ALTER TABLE bot_runs DROP COLUMN handed_over_at;
DROP INDEX workspaces_bot_handle_key;
DROP INDEX workspaces_handle_key;
CREATE UNIQUE INDEX workspaces_handle_key ON workspaces (tenant_id, owner_id, handle) WHERE deleted_at IS NULL;
DROP TABLE handles;
