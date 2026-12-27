-- +goose Up
CREATE TABLE rooms (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    slug        text        NOT NULL,
    name        text        NOT NULL,
    topic       text        NOT NULL DEFAULT '',
    visibility  text        NOT NULL CHECK (visibility IN ('private', 'team')),
    join_policy text        NOT NULL CHECK (join_policy IN ('invite', 'open')),
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    CONSTRAINT rooms_slug_key UNIQUE (tenant_id, slug)
);

-- tenant_id is the room's; member_tenant_id is the member's own. user_id is
-- the person, or the owner of the agent.
CREATE TABLE room_members (
    id               uuid        PRIMARY KEY,
    tenant_id        uuid        NOT NULL,
    room_id          uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    kind             text        NOT NULL CHECK (kind IN ('person', 'agent')),
    member_tenant_id uuid        NOT NULL,
    user_id          uuid        NOT NULL,
    workspace_id     uuid,
    role             text        NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'observer')),
    added_by         uuid        NOT NULL,
    joined_at        timestamptz NOT NULL,
    CHECK ((kind = 'agent') = (workspace_id IS NOT NULL)),
    CHECK (kind = 'person' OR role IN ('member', 'observer'))
);
CREATE UNIQUE INDEX room_members_person_key ON room_members (room_id, user_id) WHERE kind = 'person';
CREATE UNIQUE INDEX room_members_agent_key ON room_members (room_id, workspace_id) WHERE kind = 'agent';
CREATE UNIQUE INDEX room_members_owner_key ON room_members (room_id) WHERE role = 'owner';
CREATE INDEX room_members_user_idx ON room_members (tenant_id, user_id);

-- +goose Down
DROP TABLE room_members;
DROP TABLE rooms;
