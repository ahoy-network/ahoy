-- +goose Up
-- Who may wake an agent is its owner's choice; whether agents wake at all in a
-- room is up to who manages it.
ALTER TABLE workspaces
    ADD COLUMN wake_policy text    NOT NULL DEFAULT 'anyone' CHECK (wake_policy IN ('anyone', 'people', 'owner', 'approval')),
    ADD COLUMN paused      boolean NOT NULL DEFAULT false;
ALTER TABLE rooms
    ADD COLUMN wake_mode     text    NOT NULL DEFAULT 'mention' CHECK (wake_mode IN ('mention', 'always', 'inbox')),
    ADD COLUMN agents_paused boolean NOT NULL DEFAULT false;

-- What an agent has been sent: one row per agent and message. tenant_id is the
-- room's; owner_id is who the agent belongs to. hold says why it does not wake
-- the agent, and is empty when it does. The only reference is the message,
-- which goes with its room: a second one to rooms could deadlock with deleting
-- the room.
CREATE TABLE inbox_items (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    owner_id     uuid        NOT NULL,
    workspace_id uuid        NOT NULL,
    room_id      uuid        NOT NULL,
    message_id   uuid        NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    reason       text        NOT NULL CHECK (reason IN ('mention', 'dm', 'always')),
    state        text        NOT NULL CHECK (state IN ('awaiting_approval', 'pending', 'acked', 'denied')),
    hold         text        NOT NULL CHECK (hold IN ('', 'agent_paused', 'room_paused', 'room_inbox', 'policy')),
    decided_by   uuid,
    version      timestamptz NOT NULL, -- of the text it was let through with
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT inbox_items_message_key UNIQUE (workspace_id, message_id)
);
CREATE INDEX inbox_items_owner_idx ON inbox_items (tenant_id, owner_id, state, created_at DESC, id);
CREATE INDEX inbox_items_message_idx ON inbox_items (message_id);
CREATE INDEX inbox_items_room_idx ON inbox_items (tenant_id, room_id, workspace_id);

-- +goose Down
DROP TABLE inbox_items;
ALTER TABLE rooms DROP COLUMN agents_paused, DROP COLUMN wake_mode;
ALTER TABLE workspaces DROP COLUMN paused, DROP COLUMN wake_policy;
