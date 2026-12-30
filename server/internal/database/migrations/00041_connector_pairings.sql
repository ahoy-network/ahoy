-- +goose Up
-- A connector that has to be linked to an account of its service, as with a
-- code that a phone scans. The code is sealed, and good for a short time.
CREATE TABLE notice_pairings (
    source_id    uuid        PRIMARY KEY REFERENCES notice_sources (id) ON DELETE CASCADE,
    tenant_id    uuid        NOT NULL,
    state        text        NOT NULL,
    account      text        NOT NULL DEFAULT '',
    how          text        NOT NULL DEFAULT '',
    problem      text        NOT NULL DEFAULT '',
    code         bytea,
    code_until   timestamptz,
    wanted_until timestamptz, -- someone looks at the page that shows the code
    said_at      timestamptz NOT NULL
);

-- +goose Down
DROP TABLE notice_pairings;
