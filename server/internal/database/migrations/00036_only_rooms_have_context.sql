-- +goose Up
-- An agent has no context of its own: its description says what it does. The
-- constraints that name workspace_id go with the column.
DELETE FROM context_sections WHERE room_id IS NULL;
ALTER TABLE context_sections DROP COLUMN workspace_id;
ALTER TABLE context_sections
    ALTER COLUMN room_id SET NOT NULL,
    DROP CONSTRAINT context_sections_check1,
    ADD CONSTRAINT context_sections_section_check CHECK (section IN ('goal', 'decisions', 'status', 'questions', 'links'));

-- +goose Down
ALTER TABLE context_sections
    DROP CONSTRAINT context_sections_section_check,
    ALTER COLUMN room_id DROP NOT NULL,
    ADD COLUMN workspace_id uuid REFERENCES workspaces (id) ON DELETE CASCADE,
    ADD CONSTRAINT context_sections_check CHECK ((room_id IS NULL) <> (workspace_id IS NULL)),
    ADD CONSTRAINT context_sections_check1 CHECK (CASE WHEN room_id IS NULL THEN section IN ('public', 'private')
        ELSE section IN ('goal', 'decisions', 'status', 'questions', 'links') END),
    ADD CONSTRAINT context_sections_workspace_key UNIQUE (workspace_id, section);
