-- +goose Up
-- The context of a room, or of the agent of a workspace, in sections. version
-- is the current one, zero while nobody has written it. Writers hold this row.
CREATE TABLE context_sections (
    id           uuid   PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid   NOT NULL,
    room_id      uuid   REFERENCES rooms (id) ON DELETE CASCADE,
    workspace_id uuid   REFERENCES workspaces (id) ON DELETE CASCADE,
    section      text   NOT NULL,
    version      bigint NOT NULL DEFAULT 0,
    CHECK ((room_id IS NULL) <> (workspace_id IS NULL)),
    CHECK (CASE WHEN room_id IS NULL THEN section IN ('public', 'private')
        ELSE section IN ('goal', 'decisions', 'status', 'questions', 'links') END),
    CONSTRAINT context_sections_room_key UNIQUE (room_id, section),
    CONSTRAINT context_sections_workspace_key UNIQUE (workspace_id, section)
);

-- Every text a section has had. Rows are only added. author_tenant_id is the
-- author's own; author_user_id is the person, or the owner of the agent.
CREATE TABLE context_versions (
    section_id          uuid        NOT NULL REFERENCES context_sections (id) ON DELETE CASCADE,
    tenant_id           uuid        NOT NULL,
    version             bigint      NOT NULL CHECK (version > 0),
    body                text        NOT NULL,
    author_tenant_id    uuid        NOT NULL,
    author_user_id      uuid        NOT NULL,
    author_workspace_id uuid,
    author_tool         text        NOT NULL DEFAULT '',
    reverted_from       bigint      NOT NULL DEFAULT 0, -- the version whose text it brought back
    created_at          timestamptz NOT NULL,
    PRIMARY KEY (section_id, version)
);

-- +goose Down
DROP TABLE context_versions;
DROP TABLE context_sections;
