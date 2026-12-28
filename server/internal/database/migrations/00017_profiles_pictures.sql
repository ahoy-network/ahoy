-- +goose Up
ALTER TABLE people
    ADD COLUMN name_chosen boolean NOT NULL DEFAULT false, -- the person wrote it, so signing in does not replace it
    ADD COLUMN title       text    NOT NULL DEFAULT '',
    ADD COLUMN status      text    NOT NULL DEFAULT '',
    ADD COLUMN location    text    NOT NULL DEFAULT '',
    ADD COLUMN timezone    text    NOT NULL DEFAULT '', -- an IANA name
    ADD COLUMN about       text    NOT NULL DEFAULT '';

-- One picture of each person, agent and team. subject_id is the user, the
-- workspace or the tenant.
CREATE TABLE pictures (
    tenant_id    uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('person', 'agent', 'team')),
    subject_id   uuid        NOT NULL,
    version      text        NOT NULL, -- of the content
    content_type text        NOT NULL,
    data         bytea       NOT NULL,
    updated_at   timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, kind, subject_id)
);

-- +goose Down
DROP TABLE pictures;
ALTER TABLE people
    DROP COLUMN name_chosen,
    DROP COLUMN title,
    DROP COLUMN status,
    DROP COLUMN location,
    DROP COLUMN timezone,
    DROP COLUMN about;
