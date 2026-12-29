-- +goose Up
-- A guest only finds in a team what they share a channel with. The identity
-- provider has the role; this copy is written with every change of it.
ALTER TABLE team_members ADD COLUMN guest boolean NOT NULL DEFAULT false;
ALTER TABLE room_invitations ADD COLUMN guest boolean NOT NULL DEFAULT false;
-- Tokens issued before do not have the permission that tells a member from a
-- guest, so none is used any more. iamkit ends the sessions of whoever has a
-- role when its permissions change: people sign in again, once.
UPDATE auth_sessions SET access_expires_at = now();

-- +goose Down
ALTER TABLE room_invitations DROP COLUMN guest;
ALTER TABLE team_members DROP COLUMN guest;
