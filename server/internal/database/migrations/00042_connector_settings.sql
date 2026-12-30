-- +goose Up
-- What a connector lets an administrator configure, and what they chose. What
-- is secret is sealed, and apart: without its key the rest is still there.
CREATE TABLE notice_settings (
    source_id uuid        PRIMARY KEY REFERENCES notice_sources (id) ON DELETE CASCADE,
    tenant_id uuid        NOT NULL,
    specs     jsonb       NOT NULL,
    chosen    jsonb       NOT NULL,
    secrets   bytea,
    problems  jsonb       NOT NULL,
    revision  bigint      NOT NULL,
    taken     bigint      NOT NULL DEFAULT 0, -- the last revision that the connector has
    at        timestamptz NOT NULL,
    seen_at   timestamptz
);

-- +goose Down
DROP TABLE notice_settings;
