-- +goose Up
-- What reaches an agent in a channel, as its owner chose; empty is the channel's own rule.
ALTER TABLE room_members ADD COLUMN hears text NOT NULL DEFAULT '' CHECK (hears IN ('', 'notices', 'all'));
ALTER TABLE messages ADD COLUMN source text NOT NULL DEFAULT ''; -- the system a notice comes from
ALTER TABLE messages ADD COLUMN scheduled boolean NOT NULL DEFAULT false;
ALTER TABLE inbox_items DROP CONSTRAINT inbox_items_reason_check;
ALTER TABLE inbox_items ADD CONSTRAINT inbox_items_reason_check CHECK (reason IN ('mention', 'dm', 'reply', 'always', 'notice'));

-- +goose Down
DELETE FROM inbox_items WHERE reason = 'notice';
ALTER TABLE inbox_items DROP CONSTRAINT inbox_items_reason_check;
ALTER TABLE inbox_items ADD CONSTRAINT inbox_items_reason_check CHECK (reason IN ('mention', 'dm', 'reply', 'always'));
UPDATE messages SET body = source || ': ' || body WHERE source <> '' AND deleted_at IS NULL; -- or who set them up would seem to have written them
ALTER TABLE messages DROP COLUMN scheduled;
ALTER TABLE messages DROP COLUMN source;
ALTER TABLE room_members DROP COLUMN hears;
