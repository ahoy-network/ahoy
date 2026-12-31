-- +goose Up
-- The pages of connectors that open beside the conversation of a channel. One
-- without a row is not shown, nor is one whose connector is now in another room.
CREATE TABLE panels (
    tenant_id  uuid        NOT NULL,
    source_id  uuid        NOT NULL REFERENCES notice_sources (id) ON DELETE CASCADE,
    page       text        NOT NULL, -- its id in connector.yaml
    room_id    uuid        NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    shown      boolean     NOT NULL,
    guests     boolean     NOT NULL,
    updated_by uuid        NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (source_id, page)
);
CREATE INDEX panels_room_idx ON panels (room_id);

-- +goose Down
DROP TABLE panels;
