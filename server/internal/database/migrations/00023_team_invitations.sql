-- +goose Up
-- Who may bring people into a team, and whether anybody new gets in at all.
ALTER TABLE teams ADD COLUMN invite_policy text NOT NULL DEFAULT 'approval'
    CHECK (invite_policy IN ('everyone', 'approval', 'admins'));
ALTER TABLE teams ADD COLUMN invites_paused boolean NOT NULL DEFAULT false;

-- Someone who was taken out does not return with a link they still have.
ALTER TABLE team_members ADD COLUMN barred boolean NOT NULL DEFAULT false;
ALTER TABLE team_members ADD COLUMN barred_email text NOT NULL DEFAULT '';

-- Without joined_at, someone has not arrived yet and their role changed already.
ALTER TABLE team_members ALTER COLUMN joined_at DROP NOT NULL;

-- Everyone who arrives in the team starts in these rooms.
ALTER TABLE rooms ADD COLUMN is_default boolean NOT NULL DEFAULT false;
ALTER TABLE rooms ADD CONSTRAINT rooms_default_visible CHECK (NOT is_default OR (kind = 'room' AND visibility = 'team'));

CREATE TABLE team_invitations (
    id                uuid        PRIMARY KEY,
    tenant_id         uuid        NOT NULL REFERENCES teams (tenant_id) ON DELETE CASCADE,
    kind              text        NOT NULL CHECK (kind IN ('link', 'email')),
    state             text        NOT NULL CHECK (state IN ('proposed', 'open', 'declined', 'revoked')),
    token_hash        bytea,                         -- an email may not have it, when it was issued before
    email             text        NOT NULL DEFAULT '', -- in lower case
    provider_id       text        NOT NULL DEFAULT '', -- the invitation of the identity provider an open email goes with
    role              text        NOT NULL CHECK (role IN ('admin', 'member')),
    rooms             uuid[]      NOT NULL DEFAULT '{}',
    note              text        NOT NULL DEFAULT '', -- for whoever approves
    max_uses          integer     NOT NULL CHECK (max_uses > 0),
    uses              integer     NOT NULL DEFAULT 0 CHECK (uses BETWEEN 0 AND max_uses),
    invited_by        uuid        NOT NULL,
    decided_by        uuid,                          -- who approved or declined a proposal
    created_at        timestamptz NOT NULL,
    expires_at        timestamptz,                   -- a proposal has none
    CHECK (kind = 'email' OR token_hash IS NOT NULL),
    CHECK ((kind = 'email') = (email <> '')),
    CHECK (kind = 'email' OR (role = 'member' AND state <> 'proposed')),
    CHECK (state <> 'open' OR expires_at IS NOT NULL)
);
CREATE UNIQUE INDEX team_invitations_token_key ON team_invitations (token_hash) WHERE token_hash IS NOT NULL;
CREATE INDEX team_invitations_team_idx ON team_invitations (tenant_id, state, created_at DESC);
CREATE INDEX team_invitations_email_idx ON team_invitations (email) WHERE kind = 'email';

-- +goose Down
DROP TABLE team_invitations;
ALTER TABLE rooms DROP CONSTRAINT rooms_default_visible;
ALTER TABLE rooms DROP COLUMN is_default;
DELETE FROM team_members WHERE joined_at IS NULL;
ALTER TABLE team_members ALTER COLUMN joined_at SET NOT NULL;
ALTER TABLE team_members DROP COLUMN barred_email;
ALTER TABLE team_members DROP COLUMN barred;
ALTER TABLE teams DROP COLUMN invites_paused;
ALTER TABLE teams DROP COLUMN invite_policy;
