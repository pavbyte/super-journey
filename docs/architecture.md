# Architecture

`server` serves the UI and `/api/v1` on `:8080`. Authentication, membership and infrastructure settings use control Postgres. Pipeline APIs and all three data-plane processes resolve the project's Postgres and Kafka through `internal/tenancy`. Platform projects share the control database and platform broker; BYO projects use their own database and namespaced topics. See [ADR 0003](adr/0003-tenant-infrastructure.md).

## Event lifecycle

1. `ingest` listens on `:8081` at `/webhooks/{projectID}/{suffix}`. It checks the project's route and authentication and acknowledges success only after Kafka accepts the raw event. `apicaller` polls scheduled APIs and produces to the same raw topics (`ingestra.raw.1d`, `.3d`, `.7d`, `.30d`).
2. `core` maps records, produces `ingestra.events.normalized`, evaluates triggers against entity state and records delivery jobs in tenant Postgres.
3. `core` publishes commands to `ingestra.actions.outbound`. Each command identifies a schema version, project and job. `apicaller` uses the tenant ledger to claim work, execute HTTP through the configured proxy or directly, and record attempts and retries.

Topic names above use the platform prefix. For BYO, replace `ingestra.` with the effective project prefix reported by infrastructure status.

## Ordering and delivery

- Delivery is at least once. Stable IDs and unique keys limit duplicate jobs, but an HTTP request can succeed before the attempt is recorded. Downstream services should handle duplicate requests.
- State order follows normalized processing order within a partition key of project/source/entity.
