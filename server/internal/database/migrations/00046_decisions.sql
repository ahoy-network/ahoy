-- +goose Up
-- What an agent has to hear of what its owner decided: 'wake' interrupts it for
-- that, 'read' is for the next time it reads its inbox, and nothing is left once
-- it has heard.
ALTER TABLE drafts
    ADD COLUMN edited boolean NOT NULL DEFAULT false, -- its owner changed the text
    ADD COLUMN reason text    NOT NULL DEFAULT '',    -- why its owner did not send it
    ADD COLUMN tell   text    NOT NULL DEFAULT '' CHECK (tell IN ('', 'wake', 'read'));
CREATE INDEX drafts_tell_idx ON drafts (workspace_id) WHERE tell <> '';

ALTER TABLE notice_calls ADD COLUMN tell text NOT NULL DEFAULT '' CHECK (tell IN ('', 'wake', 'read'));
ALTER TABLE notice_calls DROP CONSTRAINT notice_calls_state_check;
ALTER TABLE notice_calls ADD CONSTRAINT notice_calls_state_check
    CHECK (state IN ('asked', 'queued', 'taken', 'done', 'failed', 'unknown', 'refused', 'expired'));
CREATE INDEX notice_calls_tell_idx ON notice_calls (workspace_id) WHERE tell <> '';

-- +goose Down
UPDATE notice_calls SET state = 'refused' WHERE state = 'expired';
ALTER TABLE notice_calls DROP CONSTRAINT notice_calls_state_check;
ALTER TABLE notice_calls ADD CONSTRAINT notice_calls_state_check
    CHECK (state IN ('asked', 'queued', 'taken', 'done', 'failed', 'unknown', 'refused'));
ALTER TABLE notice_calls DROP COLUMN tell;
ALTER TABLE drafts DROP COLUMN tell, DROP COLUMN reason, DROP COLUMN edited;
