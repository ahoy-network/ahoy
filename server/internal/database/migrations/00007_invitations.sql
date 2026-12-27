-- +goose Up
-- Ways into a room: a link for people of the team, or an email that also
-- invites to the team. Only the hash of a token is stored; an email invitation
-- has none when the identity provider issued its token before. max_uses zero is
-- unlimited.
CREATE TABLE room_invitations (
    id              uuid        PRIMARY KEY,
    tenant_id       uuid        NOT NULL,
    room_id         uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    kind            text        NOT NULL CHECK (kind IN ('link', 'email')),
    role            text        NOT NULL CHECK (role IN ('admin', 'member', 'observer')),
    token_hash      bytea,
    email           text        NOT NULL DEFAULT '',
    team_invitation text        NOT NULL DEFAULT '', -- the identity provider's id
    issued          boolean     NOT NULL DEFAULT false, -- Ahoy created team_invitation
    max_uses        integer     NOT NULL DEFAULT 0 CHECK (max_uses >= 0),
    uses            integer     NOT NULL DEFAULT 0 CHECK (uses >= 0),
    invited_by      uuid        NOT NULL,
    created_at      timestamptz NOT NULL,
    expires_at      timestamptz NOT NULL,
    revoked_at      timestamptz,
    CHECK (max_uses = 0 OR uses <= max_uses),
    CHECK ((kind = 'email') = (email <> '')),
    CHECK ((kind = 'email') = (team_invitation <> '')),
    CHECK (kind = 'email' OR token_hash IS NOT NULL)
);
CREATE UNIQUE INDEX room_invitations_token_key ON room_invitations (token_hash) WHERE token_hash IS NOT NULL;
CREATE INDEX room_invitations_room_idx ON room_invitations (room_id, created_at DESC);
CREATE INDEX room_invitations_email_idx ON room_invitations (tenant_id, email) WHERE kind = 'email';
CREATE INDEX room_invitations_team_idx ON room_invitations (tenant_id, team_invitation) WHERE kind = 'email';

-- +goose Down
DROP TABLE room_invitations;
