-- +goose Up
-- One immutable project identity per dedicated database. No account or
-- membership records; published_by and audit user IDs are opaque references.
CREATE TABLE projects (
    id TEXT PRIMARY KEY,
    singleton BOOLEAN UNIQUE NOT NULL DEFAULT true CHECK (singleton)
);

CREATE TABLE credentials (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    name TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('api_key','bearer','basic','header')),
    encrypted_value BYTEA NOT NULL, key_id TEXT NOT NULL DEFAULT 'v1', nonce BYTEA NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}', enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);
CREATE TABLE proxies (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    name TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('http','https','socks5')),
    host TEXT NOT NULL, port INT NOT NULL CHECK (port > 0 AND port <= 65535),
    credential_id TEXT REFERENCES credentials(id), enabled BOOLEAN NOT NULL DEFAULT true,
    connect_timeout_ms INT NOT NULL DEFAULT 5000, version INT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);
CREATE TABLE sources (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    name TEXT NOT NULL, source_type TEXT NOT NULL CHECK (source_type IN ('api_poll','webhook')),
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','paused','archived')),
    draft JSONB NOT NULL DEFAULT '{}', active_version INT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);
CREATE TABLE source_versions (
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    version INT NOT NULL, snapshot JSONB NOT NULL,
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(), published_by TEXT,
    PRIMARY KEY (source_id, version)
);
CREATE TABLE poll_schedules (
    source_id TEXT PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id), next_due_at TIMESTAMPTZ NOT NULL,
    interval_sec INT NOT NULL CHECK (interval_sec >= 5),
    lease_owner TEXT, lease_expires_at TIMESTAMPTZ, lease_token TEXT,
    enabled BOOLEAN NOT NULL DEFAULT true, updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_poll_due ON poll_schedules(next_due_at) WHERE enabled;
CREATE TABLE poll_executions (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    config_version INT NOT NULL, started_at TIMESTAMPTZ NOT NULL, finished_at TIMESTAMPTZ,
    status TEXT NOT NULL, http_status INT, duration_ms INT, proxy_ref TEXT,
    failure_category TEXT, error_message TEXT, event_id TEXT
);
CREATE INDEX idx_poll_exec_source ON poll_executions(source_id, started_at DESC);
CREATE TABLE event_index (
    event_id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    source_type TEXT NOT NULL, config_version INT NOT NULL, received_at TIMESTAMPTZ NOT NULL,
    correlation_id TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'accepted',
    kafka_topic TEXT, kafka_partition INT, kafka_offset BIGINT, metadata JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_events_project_time ON event_index(project_id, received_at DESC);
CREATE INDEX idx_events_source_time ON event_index(source_id, received_at DESC);
CREATE TABLE event_children (
    child_id TEXT PRIMARY KEY, parent_event_id TEXT NOT NULL REFERENCES event_index(event_id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id), source_id TEXT NOT NULL,
    entity_key TEXT, mapped JSONB NOT NULL DEFAULT '{}', status TEXT NOT NULL DEFAULT 'mapped',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_children_parent ON event_children(parent_event_id);
CREATE TABLE processed_events (
    processing_id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    source_id TEXT NOT NULL, child_id TEXT NOT NULL, config_version INT NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE entity_state (
    project_id TEXT NOT NULL REFERENCES projects(id), source_id TEXT NOT NULL,
    state_generation INT NOT NULL DEFAULT 1, entity_key TEXT NOT NULL,
    fields JSONB NOT NULL DEFAULT '{}', first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, source_id, state_generation, entity_key)
);
CREATE TABLE trigger_state (
    project_id TEXT NOT NULL REFERENCES projects(id), source_id TEXT NOT NULL,
    trigger_id TEXT NOT NULL, entity_key TEXT NOT NULL, last_fired_at TIMESTAMPTZ,
    cooldown_until TIMESTAMPTZ, PRIMARY KEY (project_id, source_id, trigger_id, entity_key)
);
CREATE TABLE delivery_jobs (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    source_id TEXT NOT NULL, processing_id TEXT NOT NULL, binding_or_action_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('http_action','kafka_dest','pg_dest')),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','running','retry_wait','succeeded','failed','dead_letter','cancelled','skipped')),
    attempt_count INT NOT NULL DEFAULT 0, max_attempts INT NOT NULL DEFAULT 3,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner TEXT, lease_expires_at TIMESTAMPTZ, lease_token TEXT,
    config_version INT NOT NULL, input JSONB NOT NULL, failure_category TEXT,
    correlation_id TEXT NOT NULL, event_id TEXT, child_id TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (processing_id, binding_or_action_id)
);
CREATE INDEX idx_jobs_claim ON delivery_jobs(status, next_attempt_at) WHERE status IN ('pending','retry_wait');
CREATE TABLE delivery_attempts (
    id TEXT PRIMARY KEY, job_id TEXT NOT NULL REFERENCES delivery_jobs(id) ON DELETE CASCADE,
    attempt_number INT NOT NULL, started_at TIMESTAMPTZ NOT NULL, finished_at TIMESTAMPTZ,
    status TEXT NOT NULL, http_status INT, proxy_ref TEXT, duration_ms INT,
    failure_category TEXT, error_message TEXT, response_snippet TEXT
);
CREATE INDEX idx_attempts_job ON delivery_attempts(job_id, attempt_number);
CREATE TABLE sample_payloads (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    payload JSONB NOT NULL, metadata JSONB NOT NULL DEFAULT '{}', expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE audit_logs (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), user_id TEXT,
    action TEXT NOT NULL, resource_type TEXT, resource_id TEXT,
    details JSONB NOT NULL DEFAULT '{}', created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_time ON audit_logs(created_at DESC);
CREATE TABLE webhook_routes (
    source_id TEXT PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id), path_suffix TEXT NOT NULL,
    method TEXT NOT NULL DEFAULT 'POST', enabled BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (method, path_suffix)
);
CREATE TABLE connections (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    name TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('postgres','kafka')),
    config JSONB NOT NULL DEFAULT '{}', credential_id TEXT REFERENCES credentials(id),
    enabled BOOLEAN NOT NULL DEFAULT true, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE (project_id, name)
);
CREATE TABLE destinations (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    name TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('postgres','kafka','http')),
    connection_id TEXT REFERENCES connections(id), config JSONB NOT NULL DEFAULT '{}',
    enabled BOOLEAN NOT NULL DEFAULT true, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_destinations_source ON destinations(source_id);

-- +goose Down
DROP TABLE destinations, connections, webhook_routes, audit_logs, sample_payloads,
    delivery_attempts, delivery_jobs, trigger_state, entity_state, processed_events,
    event_children, event_index, poll_executions, poll_schedules, source_versions,
    sources, proxies, credentials, projects;
