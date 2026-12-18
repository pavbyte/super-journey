-- +goose Up
-- Only outstanding invitations live here. Consumption and revocation delete
-- the row in the same transaction that records the corresponding audit event.
CREATE TABLE project_invites (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    email TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'operator', 'viewer')),
    inviter_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_digest BYTEA NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (clock_timestamp() + interval '168 hours'),
    UNIQUE (project_id, email)
);

-- +goose Down
DROP TABLE project_invites;
