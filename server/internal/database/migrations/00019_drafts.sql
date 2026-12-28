-- +goose Up
ALTER TABLE workspaces ADD COLUMN review_answers boolean NOT NULL DEFAULT false; -- its owner sends what it answers

-- prepared_with is the agent that helped a person write; reviewed says that
-- the owner of the agent that wrote it sent it.
ALTER TABLE messages ADD COLUMN prepared_with uuid, ADD COLUMN reviewed boolean NOT NULL DEFAULT false;

ALTER TABLE inbox_items DROP CONSTRAINT inbox_items_reason_check;
ALTER TABLE inbox_items ADD CONSTRAINT inbox_items_reason_check CHECK (reason IN ('mention', 'dm', 'reply', 'always'));

-- Answers that wait for a person. message_id is what they answer and
-- thread_root_id where they go. The text is erased once decided.
CREATE TABLE drafts (
    id             uuid        PRIMARY KEY,
    tenant_id      uuid        NOT NULL,
    owner_id       uuid        NOT NULL,
    workspace_id   uuid        NOT NULL,
    room_id        uuid        NOT NULL,
    message_id     uuid        NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    thread_root_id uuid,
    origin         text        NOT NULL CHECK (origin IN ('asked', 'review')),
    state          text        NOT NULL CHECK (state IN ('asked', 'ready', 'sending', 'sent', 'dropped')),
    body           text        NOT NULL DEFAULT '',
    tool           text        NOT NULL DEFAULT '',
    client_key     text,
    sent_id        uuid,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    delivered_at   timestamptz
);
CREATE INDEX drafts_owner_idx ON drafts (tenant_id, owner_id, created_at DESC, id) WHERE state IN ('asked', 'ready', 'sending');
CREATE INDEX drafts_message_idx ON drafts (message_id);
CREATE UNIQUE INDEX drafts_asked_key ON drafts (owner_id, message_id) WHERE origin = 'asked' AND state IN ('asked', 'ready', 'sending');
CREATE UNIQUE INDEX drafts_client_key ON drafts (workspace_id, room_id, client_key) WHERE client_key IS NOT NULL;

-- +goose Down
DROP TABLE drafts;
DELETE FROM inbox_items WHERE reason = 'reply';
ALTER TABLE inbox_items DROP CONSTRAINT inbox_items_reason_check;
ALTER TABLE inbox_items ADD CONSTRAINT inbox_items_reason_check CHECK (reason IN ('mention', 'dm', 'always'));
ALTER TABLE messages DROP COLUMN reviewed, DROP COLUMN prepared_with;
ALTER TABLE workspaces DROP COLUMN review_answers;
