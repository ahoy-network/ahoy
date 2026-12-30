-- +goose Up
-- A team may have several machines for its bots, and each bot runs on one.
ALTER TABLE bot_runners DROP CONSTRAINT bot_runners_pkey;
ALTER TABLE bot_runners DROP CONSTRAINT bot_runners_id_key;
ALTER TABLE bot_runners ADD PRIMARY KEY (id);
CREATE INDEX bot_runners_tenant ON bot_runners (tenant_id, created_at, id);

ALTER TABLE bot_runs
    ADD COLUMN runner_id uuid,
    ADD COLUMN left_ids  uuid[] NOT NULL DEFAULT '{}'; -- the machines it left, which still have to delete it
UPDATE bot_runs r SET runner_id = m.id FROM bot_runners m WHERE m.tenant_id = r.tenant_id;
-- One without a machine is off until it has one.
UPDATE bot_runs SET is_on = false WHERE runner_id IS NULL;

-- +goose Down
ALTER TABLE bot_runs DROP COLUMN left_ids, DROP COLUMN runner_id;
DELETE FROM bot_runners a USING bot_runners b WHERE a.tenant_id = b.tenant_id AND (a.created_at, a.id) > (b.created_at, b.id);
DROP INDEX bot_runners_tenant;
ALTER TABLE bot_runners DROP CONSTRAINT bot_runners_pkey;
ALTER TABLE bot_runners ADD PRIMARY KEY (tenant_id);
ALTER TABLE bot_runners ADD CONSTRAINT bot_runners_id_key UNIQUE (id);
