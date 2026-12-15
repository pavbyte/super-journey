-- +goose Up
-- A missing row is the default ready platform binding (version 0).
CREATE TABLE tenant_infra (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    mode TEXT NOT NULL CHECK (mode IN ('platform','byo')),
    status TEXT NOT NULL CHECK (status IN ('pending','ready','error')),
    version BIGINT NOT NULL CHECK (version > 0),
    last_checked_at TIMESTAMPTZ
);

CREATE TABLE tenant_byo_bindings (
    project_id TEXT PRIMARY KEY REFERENCES tenant_infra(project_id) ON DELETE CASCADE,
    version BIGINT NOT NULL,
    key_id TEXT NOT NULL,
    nonce BYTEA NOT NULL CHECK (octet_length(nonce) = 12),
    ciphertext BYTEA NOT NULL
);

-- Serialize a late publish or delivery enqueue with the switch guard, even
-- when its request resolved the old platform binding before the change.
-- +goose StatementBegin
CREATE FUNCTION require_platform_binding() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM 1 FROM projects WHERE id = NEW.project_id FOR SHARE;
    IF EXISTS (SELECT 1 FROM tenant_infra WHERE project_id = NEW.project_id
               AND (mode <> 'platform' OR status <> 'ready')) THEN
        RAISE EXCEPTION 'platform binding is not active';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER platform_publish BEFORE INSERT OR UPDATE OF status, active_version ON sources
    FOR EACH ROW WHEN (NEW.status = 'active') EXECUTE FUNCTION require_platform_binding();
CREATE TRIGGER platform_enqueue BEFORE INSERT OR UPDATE OF status ON delivery_jobs
    FOR EACH ROW WHEN (NEW.status IN ('pending','retry_wait','running')) EXECUTE FUNCTION require_platform_binding();

-- +goose Down
DROP TRIGGER platform_enqueue ON delivery_jobs;
DROP TRIGGER platform_publish ON sources;
DROP FUNCTION require_platform_binding();
DROP TABLE tenant_byo_bindings;
DROP TABLE tenant_infra;
