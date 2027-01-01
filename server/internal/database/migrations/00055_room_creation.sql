-- +goose Up
-- Who creates rooms in each team. A team without a row lets every member.
-- people are the chosen ones, which count only when who says so.
CREATE TABLE room_creation (
    tenant_id uuid   PRIMARY KEY,
    who       text   NOT NULL CHECK (who IN ('everyone', 'chosen', 'admins')),
    people    uuid[] NOT NULL DEFAULT '{}'
);

-- +goose Down
DROP TABLE room_creation;
