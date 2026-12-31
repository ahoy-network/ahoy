-- +goose Up
-- When the last session that left each workspace was last alive. The session
-- itself goes when it ends, and without this it looked as if there never was one.
CREATE TABLE agent_last_seen (
    tenant_id    uuid        NOT NULL,
    workspace_id uuid        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    seen_at      timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, workspace_id)
);
-- Those that left before are only in the audit.
INSERT INTO agent_last_seen (tenant_id, workspace_id, seen_at)
SELECT w.tenant_id, w.id, max(a.occurred_at)
FROM audit_events a
JOIN workspaces w ON w.tenant_id = a.tenant_id AND w.id::text = a.subject_id
WHERE a.action = 'agentsession.detached' AND a.subject_kind = 'workspace'
GROUP BY w.tenant_id, w.id;

-- +goose Down
DROP TABLE agent_last_seen;
