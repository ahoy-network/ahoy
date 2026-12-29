-- +goose Up
ALTER TABLE inbox_items DROP CONSTRAINT inbox_items_reason_check;
ALTER TABLE inbox_items ADD CONSTRAINT inbox_items_reason_check CHECK (reason IN ('mention', 'dm', 'reply', 'thread', 'always', 'notice'));

-- +goose Down
UPDATE inbox_items SET reason = 'reply' WHERE reason = 'thread';
ALTER TABLE inbox_items DROP CONSTRAINT inbox_items_reason_check;
ALTER TABLE inbox_items ADD CONSTRAINT inbox_items_reason_check CHECK (reason IN ('mention', 'dm', 'reply', 'always', 'notice'));
