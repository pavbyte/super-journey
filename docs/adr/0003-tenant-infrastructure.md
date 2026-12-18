# ADR 0003: Resolve pipeline storage per project

Status: Accepted

## Decision

Keep users, sessions, projects, membership, infrastructure status, encrypted BYO bindings and provisioning audit records in the control database (`DATABASE_URL`). Platform projects, including projects without a `tenant_infra` row, share a separate pipeline database (`PIPELINE_DATABASE_URL`) and the existing `KAFKA_BROKERS`. The two URLs are required. There is no single-database fallback.

The shared pipeline schema stores project and user IDs without foreign keys to the control database. Creating a project writes only to control. Pipeline configuration, credentials, schedules, routes, events, deliveries and their audit records are scoped by project. The BYO singleton schema is not used for shared storage.

BYO changes both stores together. The customer's Postgres holds pipeline configuration, credentials, schedules, routes, event indexes, samples, state and delivery history. Customer Kafka carries raw, normalized, dead-letter and action records. The effective topic prefix is `<base>.<hex SHA-256 of project ID>.`, with `ingestra` as the default base. A custom base cannot remove the project component.

## Provisioning and trust

- Test checks connectivity and database ownership without claiming the database or creating topics. Apply reserves a new binding generation as `pending`, reconnects to both systems, verifies ownership, runs embedded tenant migrations and provisions topics. Only a successful apply activates the binding.
- Supply an empty dedicated database with permission to create and manage objects in `public`. The `ingestra_owner` marker reserves it for one project, including after a partial migration. The tenant schema has a singleton project row, not SaaS user/session tables. Allow Kafka topic creation and the required produce, consume and consumer-group operations.
- The control plane stores the binding with its project and version in an AES-GCM encrypted envelope. Share the same protected `ENCRYPTION_KEY` across processes. Infrastructure status exposes mode, status, last check and effective prefix, not saved passwords. Audit records track tests, connections and migrations.
- Outside development both connections require TLS and public endpoints, including broker-advertised addresses. Optional SASL uses PLAIN with both credentials. An optional PEM CA bundle replaces system roots for both connections.

## Consequences

Every resolution checks control-plane status even when clients are cached by project and version. A pending, failed or undecipherable binding blocks access instead of falling back to platform data. Correct the configuration and reapply after a provisioning error.

Platform publication, source activation, evaluation/enqueue and manual retries acquire a shared lock on the control project, reread its binding and hold the lock through the pipeline commit. Switching takes an exclusive project lock before checking the old pipeline for activity. Existing outstanding jobs prevent a switch until drained. These application guards do not protect direct SQL writes; restrict pipeline write access to Ingestra. BYO keeps its local database triggers.

Pause active published sources and drain pending, running and retrying deliveries before switching. Switching redirects future work; it does not transfer or erase existing pipeline records, backlog or topics. Returning to platform removes the saved BYO binding. The customer remains responsible for backups and retention on customer infrastructure.
