-- +goose Up
-- The teams of this installation: which organization of the identity provider
-- each one is, and its address. People see a team as a "server".
CREATE TABLE teams (
    tenant_id       uuid        PRIMARY KEY,
    organization_id uuid        NOT NULL,
    slug            text        NOT NULL,
    name            text        NOT NULL,
    created_at      timestamptz NOT NULL,
    CONSTRAINT teams_organization_key UNIQUE (organization_id),
    CONSTRAINT teams_slug_key UNIQUE (slug)
);

-- Who has been in each team. The identity provider says who is in it and what
-- they may do; left_at only closes the door, and does so at once.
CREATE TABLE team_members (
    tenant_id uuid        NOT NULL,
    user_id   uuid        NOT NULL,
    joined_at timestamptz NOT NULL,
    left_at   timestamptz,
    PRIMARY KEY (tenant_id, user_id)
);
CREATE INDEX team_members_user_idx ON team_members (user_id) WHERE left_at IS NULL;

INSERT INTO team_members (tenant_id, user_id, joined_at) SELECT tenant_id, user_id, created_at FROM people;

-- +goose Down
DROP TABLE team_members;
DROP TABLE teams;
