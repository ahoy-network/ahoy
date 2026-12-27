-- +goose Up
ALTER TABLE rooms ADD COLUMN context_requires_approval boolean NOT NULL DEFAULT false;
ALTER TABLE context_versions ADD COLUMN approved_by uuid; -- the person who let an agent's text in

-- What an agent wants a section to say. The text never changes: another one is
-- another proposal. version is the one it became, zero until approved.
CREATE TABLE context_proposals (
    id                  uuid        PRIMARY KEY,
    section_id          uuid        NOT NULL REFERENCES context_sections (id) ON DELETE CASCADE,
    tenant_id           uuid        NOT NULL,
    base_version        bigint      NOT NULL CHECK (base_version >= 0),
    body                text        NOT NULL,
    author_tenant_id    uuid        NOT NULL,
    author_user_id      uuid        NOT NULL,
    author_workspace_id uuid        NOT NULL,
    author_tool         text        NOT NULL DEFAULT '',
    state               text        NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'replaced')),
    version             bigint      NOT NULL DEFAULT 0,
    decided_by          uuid,
    created_at          timestamptz NOT NULL,
    decided_at          timestamptz
);
CREATE UNIQUE INDEX context_proposals_pending_key ON context_proposals (section_id, author_workspace_id) WHERE state = 'pending';

-- +goose Down
DROP TABLE context_proposals;
ALTER TABLE context_versions DROP COLUMN approved_by;
ALTER TABLE rooms DROP COLUMN context_requires_approval;
