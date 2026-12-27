-- +goose Up
-- A direct message is a room of kind dm, without slug or name. dm_key says
-- between whom it is.
ALTER TABLE rooms ADD COLUMN kind text NOT NULL DEFAULT 'room' CHECK (kind IN ('room', 'dm')), ADD COLUMN dm_key text;
ALTER TABLE rooms ALTER COLUMN kind DROP DEFAULT;
ALTER TABLE rooms ADD CHECK ((kind = 'dm') = (dm_key IS NOT NULL)), ADD CHECK (kind = 'room' OR visibility = 'private');
ALTER TABLE rooms DROP CONSTRAINT rooms_slug_key;
CREATE UNIQUE INDEX rooms_slug_key ON rooms (tenant_id, slug) WHERE kind = 'room';
CREATE UNIQUE INDEX rooms_dm_key ON rooms (tenant_id, dm_key);
CREATE INDEX room_members_workspace_idx ON room_members (tenant_id, workspace_id) WHERE kind = 'agent';

-- The two counters of a conversation. seq is a message's position and never
-- changes; rev grows with every change, so "what changed after rev N" misses
-- nothing. Writers hold this row, which keeps both without gaps.
CREATE TABLE message_streams (
    room_id   uuid   PRIMARY KEY REFERENCES rooms (id) ON DELETE CASCADE,
    tenant_id uuid   NOT NULL,
    seq       bigint NOT NULL DEFAULT 0,
    rev       bigint NOT NULL DEFAULT 0
);

-- tenant_id is the room's; author_tenant_id is the author's own.
-- author_user_id is the person, or the owner of the agent.
CREATE TABLE messages (
    id                  uuid        PRIMARY KEY,
    tenant_id           uuid        NOT NULL,
    room_id             uuid        NOT NULL REFERENCES message_streams (room_id) ON DELETE CASCADE,
    seq                 bigint      NOT NULL,
    rev                 bigint      NOT NULL,
    thread_root_id      uuid        REFERENCES messages (id) ON DELETE CASCADE,
    author_tenant_id    uuid        NOT NULL,
    author_user_id      uuid        NOT NULL,
    author_workspace_id uuid,
    author_tool         text        NOT NULL DEFAULT '',
    body                text        NOT NULL,
    client_key          text,
    replies             integer     NOT NULL DEFAULT 0,
    last_reply_at       timestamptz,
    created_at          timestamptz NOT NULL,
    edited_at           timestamptz,
    deleted_at          timestamptz,
    CHECK (deleted_at IS NULL OR body = ''),
    CONSTRAINT messages_seq_key UNIQUE (room_id, seq),
    CONSTRAINT messages_rev_key UNIQUE (room_id, rev)
);
CREATE INDEX messages_timeline_idx ON messages (room_id, seq) WHERE thread_root_id IS NULL;
CREATE INDEX messages_thread_idx ON messages (thread_root_id, seq) WHERE thread_root_id IS NOT NULL;
CREATE UNIQUE INDEX messages_client_key ON messages (room_id, author_user_id, author_workspace_id, client_key)
    NULLS NOT DISTINCT WHERE client_key IS NOT NULL;

-- handle is the mention as written, to find it in the body after a rename.
CREATE TABLE message_mentions (
    message_id   uuid    NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    tenant_id    uuid    NOT NULL,
    position     integer NOT NULL,
    user_id      uuid    NOT NULL,
    workspace_id uuid,
    handle       text    NOT NULL,
    PRIMARY KEY (message_id, position)
);

-- How far each person has read.
CREATE TABLE message_reads (
    room_id   uuid   NOT NULL REFERENCES message_streams (room_id) ON DELETE CASCADE,
    tenant_id uuid   NOT NULL,
    user_id   uuid   NOT NULL,
    seq       bigint NOT NULL,
    PRIMARY KEY (room_id, user_id)
);

-- +goose Down
DROP TABLE message_reads;
DROP TABLE message_mentions;
DROP TABLE messages;
DROP TABLE message_streams;
DROP INDEX room_members_workspace_idx;
DELETE FROM rooms WHERE kind = 'dm';
DROP INDEX rooms_dm_key;
DROP INDEX rooms_slug_key;
ALTER TABLE rooms DROP COLUMN dm_key, DROP COLUMN kind;
ALTER TABLE rooms ADD CONSTRAINT rooms_slug_key UNIQUE (tenant_id, slug);
