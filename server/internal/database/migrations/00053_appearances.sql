-- +goose Up
-- The theme each person chose. It is of the person, in every team of theirs:
-- tenant_id is only the team they were in when they chose it.
CREATE TABLE appearances (
    user_id   uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    theme     text NOT NULL
);

-- +goose Down
DROP TABLE appearances;
