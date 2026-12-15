-- +goose Up
ALTER TABLE projects ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT false;

-- +goose StatementBegin
CREATE FUNCTION require_tenant_binding() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM 1 FROM projects WHERE id = NEW.project_id AND enabled FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'tenant binding is not active';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER tenant_publish BEFORE INSERT OR UPDATE OF status, active_version ON sources
    FOR EACH ROW WHEN (NEW.status = 'active') EXECUTE FUNCTION require_tenant_binding();
CREATE TRIGGER tenant_enqueue BEFORE INSERT OR UPDATE OF status ON delivery_jobs
    FOR EACH ROW WHEN (NEW.status IN ('pending','retry_wait','running')) EXECUTE FUNCTION require_tenant_binding();

-- +goose Down
DROP TRIGGER tenant_enqueue ON delivery_jobs;
DROP TRIGGER tenant_publish ON sources;
DROP FUNCTION require_tenant_binding();
ALTER TABLE projects DROP COLUMN enabled;
