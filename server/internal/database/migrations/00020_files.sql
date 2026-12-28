-- +goose Up
-- What each team allows. A team without a row has the default.
CREATE TABLE file_policies (
    tenant_id   uuid        PRIMARY KEY,
    people      boolean     NOT NULL,
    agents      text        NOT NULL CHECK (agents IN ('free', 'ask', 'none')),
    max_bytes   bigint      NOT NULL,
    space_bytes bigint      NOT NULL,
    updated_by  uuid        NOT NULL,
    updated_at  timestamptz NOT NULL
);

-- What is known of each file; the content is kept elsewhere. It is complete
-- when received = size. draft_id and message_id say what has it, and one with
-- expires_at goes if nothing keeps it by then.
CREATE TABLE files (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    owner_id     uuid        NOT NULL,
    workspace_id uuid,
    name         text        NOT NULL,
    size         bigint      NOT NULL CHECK (size > 0),
    received     bigint      NOT NULL CHECK (received BETWEEN 0 AND size),
    type         text        NOT NULL DEFAULT '',
    width        integer     NOT NULL DEFAULT 0,
    height       integer     NOT NULL DEFAULT 0,
    room_id      uuid,
    draft_id     uuid,
    message_id   uuid,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz
);
CREATE INDEX files_expires_idx ON files (tenant_id, expires_at) WHERE expires_at IS NOT NULL;
CREATE INDEX files_room_idx ON files (tenant_id, room_id) WHERE room_id IS NOT NULL;

-- The files of a message, as it shows them. A file is in one message only.
CREATE TABLE message_files (
    message_id uuid    NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    tenant_id  uuid    NOT NULL,
    position   integer NOT NULL,
    file_id    uuid    NOT NULL,
    name       text    NOT NULL,
    size       bigint  NOT NULL,
    type       text    NOT NULL,
    width      integer NOT NULL,
    height     integer NOT NULL,
    PRIMARY KEY (message_id, position),
    CONSTRAINT message_files_file_key UNIQUE (file_id)
);

-- The owner may be stricter than the team with their agent.
ALTER TABLE workspaces ADD COLUMN files text NOT NULL DEFAULT 'free' CHECK (files IN ('free', 'ask', 'none'));

-- A file waits for the owner's approval also when it answers nothing.
ALTER TABLE drafts ALTER COLUMN message_id DROP NOT NULL, ADD COLUMN files jsonb NOT NULL DEFAULT '[]';
ALTER TABLE drafts DROP CONSTRAINT drafts_origin_check;
ALTER TABLE drafts ADD CONSTRAINT drafts_origin_check CHECK (origin IN ('asked', 'review', 'file'));

-- +goose Down
DELETE FROM drafts WHERE message_id IS NULL OR origin = 'file';
ALTER TABLE drafts DROP CONSTRAINT drafts_origin_check;
ALTER TABLE drafts ADD CONSTRAINT drafts_origin_check CHECK (origin IN ('asked', 'review'));
ALTER TABLE drafts ALTER COLUMN message_id SET NOT NULL, DROP COLUMN files;
ALTER TABLE workspaces DROP COLUMN files;
DROP TABLE message_files;
DROP TABLE files;
DROP TABLE file_policies;
