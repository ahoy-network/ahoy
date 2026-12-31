-- +goose Up
-- How far each person has read a thread. Reading a room no longer reads its
-- threads: message_reads.seq is of what is outside them, and threads_seq is up
-- to where all of them were read at once, as they were until now.
CREATE TABLE thread_reads (
    thread_id uuid   NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    tenant_id uuid   NOT NULL,
    user_id   uuid   NOT NULL,
    seq       bigint NOT NULL,
    PRIMARY KEY (thread_id, user_id)
);
ALTER TABLE message_reads ADD COLUMN threads_seq bigint NOT NULL DEFAULT 0;
UPDATE message_reads SET threads_seq = seq;
CREATE INDEX messages_threads_idx ON messages (room_id, last_reply_at) WHERE replies > 0;

-- +goose Down
DROP INDEX messages_threads_idx;
ALTER TABLE message_reads DROP COLUMN threads_seq;
DROP TABLE thread_reads;
