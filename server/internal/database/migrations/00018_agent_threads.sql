-- +goose Up
-- Between two agents, a message outside threads starts a question and its
-- thread has the answers. What was said up to threads_after is from before
-- that, and is shown as a single stretch.
ALTER TABLE message_streams ADD COLUMN threads_after bigint NOT NULL DEFAULT 0;
UPDATE message_streams s SET threads_after = s.seq FROM rooms r
    WHERE r.id = s.room_id AND r.tenant_id = s.tenant_id AND r.dm_key LIKE 'agents:%';

-- +goose Down
ALTER TABLE message_streams DROP COLUMN threads_after;
