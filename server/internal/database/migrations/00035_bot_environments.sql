-- +goose Up
-- A bot may run in several environments. The key of each says which one it is,
-- how many there are and how many conversations it has at once. Zero is a key of
-- an agent that is not shared out.
ALTER TABLE workspace_keys
    ADD COLUMN place   integer NOT NULL DEFAULT 0,
    ADD COLUMN places  integer NOT NULL DEFAULT 0,
    ADD COLUMN at_once integer NOT NULL DEFAULT 0;

-- One session per environment.
ALTER TABLE agent_sessions ADD COLUMN place integer NOT NULL DEFAULT 0;
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_pkey;
ALTER TABLE agent_sessions ADD PRIMARY KEY (tenant_id, workspace_id, place);

-- The conversation of what an agent was sent: the thread it is in or begins.
-- What a person says in a direct message, outside of a thread, has none.
ALTER TABLE inbox_items ADD COLUMN thread_id uuid;
UPDATE inbox_items i SET thread_id = coalesce(m.thread_root_id, m.id)
FROM messages m, rooms r
WHERE m.id = i.message_id AND r.id = i.room_id
  AND (m.thread_root_id IS NOT NULL OR r.kind <> 'dm' OR m.author_workspace_id IS NOT NULL);

-- Which environment of an agent has each conversation. It keeps it, because
-- there is where the conversation is remembered.
CREATE TABLE inbox_places (
    tenant_id    uuid    NOT NULL,
    workspace_id uuid    NOT NULL,
    room_id      uuid    NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    thread_id    uuid,
    place        integer NOT NULL,
    CONSTRAINT inbox_places_key UNIQUE NULLS NOT DISTINCT (tenant_id, workspace_id, room_id, thread_id)
);
CREATE INDEX inbox_places_room_idx ON inbox_places (room_id);

-- +goose Down
DROP TABLE inbox_places;
ALTER TABLE inbox_items DROP COLUMN thread_id;
DELETE FROM agent_sessions WHERE place > 1;
DELETE FROM agent_sessions a USING agent_sessions b
    WHERE a.tenant_id = b.tenant_id AND a.workspace_id = b.workspace_id AND a.place = 1 AND b.place = 0;
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_pkey;
ALTER TABLE agent_sessions ADD PRIMARY KEY (tenant_id, workspace_id);
ALTER TABLE agent_sessions DROP COLUMN place;
ALTER TABLE workspace_keys DROP COLUMN place, DROP COLUMN places, DROP COLUMN at_once;
