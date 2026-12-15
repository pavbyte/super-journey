# Ingestra V1 — Product Specification and Codex Implementation Guide

**Status:** Proposed implementation baseline  
**Working name:** Ingestra (not a cleared trademark)  
**Product:** Self-hosted event ingestion, transformation, persistence and trigger gateway  
**Audience:** Codex / software engineering contributors

---

## 0. Instructions to Codex

Implement this specification in the repository provided to you. First inspect the existing repository, its instructions (including any `AGENTS.md`), dependencies and conventions. If it is empty, initialize the monorepo described below. Preserve compatible existing work; do not replace unrelated code. Do not silently change the product scope or introduce infrastructure dependencies.

Work incrementally by the milestones in section 19. Start with a runnable vertical slice, then extend it. For each milestone:

1. Inspect the relevant code and identify the changes required.
2. Implement working backend, migrations, UI and tests as applicable; do not substitute mock dashboards or placeholder handlers for actual functionality.
3. Run the relevant tests, formatters, linters and builds. Report commands, results and any failures honestly.
4. Update `README.md`, API documentation and `docs/implementation-status.md` with implemented features, known limitations and next steps.
5. Keep configuration and interfaces stable where practical. Document consequential deviations from this specification in `docs/adr/`.

If a decision is not specified, use the simplest secure option compatible with the stated architecture. Ask for clarification only when an important product decision cannot safely be made. Do not claim tests passed unless executed. Do not deploy to external environments, call real customer systems, add real secrets or access employer infrastructure. Use synthetic payloads and local mock APIs in tests. Do not commit generated credentials, `.env` secrets, logs, database dumps or private payloads.

**Initial task:** implement milestone M0 and the first end-to-end vertical slice M1. If the execution budget permits, continue in milestone order; otherwise leave a runnable repository and a precise implementation status. Do not attempt all modules at once or build a large unused abstraction framework.

---

## 1. Product vision

Ingestra lets an engineering team deploy one service and onboard many integrations without writing or redeploying a custom receiver for each source. A user can:

- Configure a REST API, execute a test request, view the actual JSON response, and poll the endpoint on a schedule.
- Create their own inbound webhook endpoint and capture a real sample payload.
- Select fields from a visual JSON tree, rename them, cast their types, and preview the mapped event.
- Choose independently what is retained as a raw event, exposed to rules, persisted to a database, or published to a Kafka destination.
- Define rules on mapped fields, including changes from previous values.
- Execute one or multiple HTTP actions on a match; each action has its own URL, method, credentials, body, timeout, retry policy and proxy selection.
- Define reusable proxies centrally; select a named proxy or explicitly choose direct/no proxy for any outbound HTTP operation.
- Inspect the ingestion, mapping, destination and action lifecycle, troubleshoot failures, and replay events safely.

Ingestra is **not** a general-purpose workflow automation engine, API gateway replacement, database engine or AI orchestration product. External AI services are ordinary HTTP destinations receiving explicitly selected fields.

### V1 scope

JSON over HTTP/HTTPS; API polling and dynamically registered webhook paths; Kafka durable ingestion and optional external Kafka destinations; PostgreSQL persistence; reusable proxies and credentials; mapping; stateful and stateless conditions; HTTP actions; operational dashboard; safe replay; self-hosted Docker Compose deployment.

### Explicit non-goals

Integrated custom domain management and automatic TLS issuance (V2; external reverse proxy/Ingress is sufficient in V1), hosted SaaS, hard multi-tenant security boundaries, arbitrary code execution, DAGs/loops/branching between actions, action-response chaining, native AI agents, OAuth2 refresh flows, additional database types, arbitrary binary formats, WebSocket/gRPC, Kafka replacement, cross-source joins, multi-region operation. Do not add Redis, Elasticsearch, Kubernetes operators or a second message broker for V1.

---

## 2. Architecture and stack

Use a modular Go backend and React dashboard, with two process roles built from one repository/image: `server` and `worker`. A local Compose deployment may run one of each; workers should be horizontally scalable where stated. Use supported stable dependency versions, pin them in lockfiles/module manifests and container tags, and document the selected versions. Do not use floating `latest` tags.

| Layer | Technology |
|---|---|
| Backend | Go, standard `net/http`, Chi |
| Frontend | React, TypeScript, Vite, shadcn/ui or equivalent accessible primitives |
| Internal event bus | Apache Kafka (KRaft for local development), franz-go |
| Configuration / state / execution index | PostgreSQL, pgx, SQL migrations |
| Field mapping | JSONPath subset with documented semantics |
| Rules | Typed structured condition AST; CEL-Go only if useful internally, no arbitrary user scripting |
| Outbound calls | Shared Go HTTP transport factory, explicit proxy routing |
| Metrics / tracing / logs | Prometheus, OpenTelemetry, structured `slog` |
| Tests | Go tests, Testcontainers or Compose integration tests, frontend unit/E2E tests, k6 |
| Packaging | Docker Compose, multi-stage Docker image, non-root containers |

```mermaid
flowchart TD
  UI[React dashboard] --> CP[Control plane REST API]
  CP --> PG[(PostgreSQL config and state)]
  WEB[Dynamic webhook receiver] --> RAW[(Kafka raw retention tiers)]
  POLL[Polling scheduler and HTTP client] --> RAW
  CP --> WEB
  PG --> POLL
  RAW --> MAP[Mapping worker]
  MAP --> NORM[(Kafka normalized events)]
  NORM --> EVAL[State and rule evaluation]
  EVAL --> PG
  EVAL --> JOBS[Transactional delivery jobs / outbox]
  JOBS --> WORK[Destination and action workers]
  WORK --> DB[(External PostgreSQL)]
  WORK --> KAFKA[(External Kafka)]
  WORK --> HTTP[External HTTP and AI APIs]
  PROXY[Proxy and credential registry] --> POLL
  PROXY --> WORK
  RAW --> INDEX[Event explorer metadata index]
  WORK --> INDEX
  INDEX --> PG
```

Control plane: config CRUD, auth, versions, previews, capture, audit, dashboard. Data plane: receiver, scheduler, Kafka producers/consumers, mapping, state/rules, delivery, retry and replay. Use the database as durable source of truth for configuration and scheduled jobs. Cache immutable versions with bounded TTL and invalidation; make config activation atomic. Separate slow outbound work from ingestion and mapping using bounded queues and independent worker pools.

### Repository layout

```text
ingestra/
  cmd/server/main.go
  cmd/worker/main.go
  internal/
    api/ auth/ config/ sources/ webhooks/ polling/
    proxies/ credentials/ httpclient/ events/ kafka/
    mapping/ rules/ state/ actions/ destinations/
    scheduler/ retry/ replay/ telemetry/ storage/
  web/src/                    # React application
  migrations/
  deployments/                # Compose and container build files
  tests/integration/
  tests/load/
  docs/adr/
  docs/examples/
  docs/openapi.yaml
  docs/implementation-status.md
  .env.example
  Makefile
  README.md
  go.mod
```

Adapt layout to existing repository conventions. Avoid one interface per trivial function; abstract external systems and components needing test doubles.

---

## 3. Core resource model and lifecycle

A project groups sources, mappings, triggers, destinations, proxies and credentials. V1 supports one self-hosted organization with project grouping and admin/operator/viewer permissions; projects are not advertised as strong tenant isolation. Scope all queries and references to authorized projects. Public webhook ingress is a separate route namespace from the authenticated management API.

A source is either `webhook` or `api_poll`, with draft configuration and an active immutable version. Lifecycle: `draft -> active -> paused -> active`, with archive as terminal for new ingestion. Changes are made to drafts and explicitly published. Publishing validates paths, references, fields, rules, credentials and policies and creates a version snapshot of mappings, triggers, actions, destinations and referenced proxy configurations. Secrets are references, not copied plaintext; credential rotation may resolve current active secret at delivery time and must be documented/audited. Historical configurations remain resolvable while events/jobs depend on them. Deletion of a referenced resource is blocked; disabling a credential or proxy must prevent new use and produce a visible failure, not silently route direct.

A capture/test operation is isolated from production delivery: it never runs actions or writes customer destinations automatically. A test sample can be pasted/imported, received via an authenticated short-lived capture URL, or obtained by a manual HTTP test. Capture expiration and sample retention are configurable and bounded. The UI shows the actual request/response, status, elapsed time and truncation with secrets redacted. Publishing requires a valid configuration, not a live successful network call.

---

## 4. API polling source

Build a Postman-style request configuration and sample response viewer.

| Field | Behaviour |
|---|---|
| Name / project | Required |
| Method | GET by default; optionally POST/PUT/PATCH with explicit acknowledgement of repeated side effects |
| URL | Validated http/https URL, fixed origin in V1 |
| Headers and query parameters | Structured key/value editor, credential references supported |
| Body | Optional JSON body |
| Auth | None, API key, bearer, Basic, referenced credentials |
| Proxy | Explicit `direct` or named proxy |
| TLS | Validate certificates; optional approved custom CA |
| Schedule | Fixed interval, minimum 5 seconds (initial default 30 seconds) |
| Timeout | Default 10 seconds, bounded, includes body read |
| Accepted statuses | Default 2xx, explicitly configurable |
| Raw retention | One of supported retention tiers |
| Record selector | Root object or array path; configured in mapping |
| Enabled | Draft / active / paused |

**Test request:** user explicitly clicks Send; show HTTP status, sanitized headers, timing and a size-limited JSON tree. Warn if method is non-read-only. No trigger, automatic persistence or scheduling occurs. Allow mapping from this captured response.

**Scheduler:** use PostgreSQL due-time records and bounded worker concurrency. Claim due sources using transaction-safe leases with owner, expiry and fencing token; renew while running and prevent stale workers from committing scheduler updates. Set next due time without catch-up storms (skip missed intervals by default). Permit at most one active attempt per source under normal operation; network partitions/process failures may cause duplicate calls, so use stable poll execution IDs and idempotency where possible. Disable scheduling when source paused; in-flight requests may complete. Track start, finish, status, HTTP code, duration, proxy and failure category. Use jitter and bounded exponential backoff; respect valid `Retry-After` on 429/503. A failed or oversized/non-JSON response must not become a successful mapped event. Expose failures in poll history. V1 does not implement pagination/cursors automatically; document this limitation.

---

## 5. Dynamic inbound webhook endpoints

Allow users to register endpoints at runtime, without editing code, Nginx or restarting services. Example: `POST https://ingest.example.com/webhooks/payments/status`.

- Fixed path namespace `/webhooks/`, user-defined exact suffix, no regex/wildcard route templates in V1. Validate path normalization and reject reserved paths, ambiguous encodings, traversal, trailing-slash collisions and duplicate method/path registrations. Methods POST, PUT, PATCH; extend only if required.
- Auth: API key, bearer token, Basic or configurable HMAC-SHA256 signature of raw body. Specify signature encoding/header and support timestamp validation where sender supports it. No-auth only with explicit administrative approval; capture routes need separate short-lived tokens.
- Configurable static response status (200/201/202/204) and optional static body (none for 204). No dynamic action response passthrough; downstream delivery is async.
- Per-source request-size limit (default 1 MiB), concurrency and rate limits, optional trusted IP allowlist; forwarded client IP is trusted only from configured reverse proxies. Accept JSON and validate body; reject malformed requests with 400, unauthorized with 401/403, oversized with 413, rate-limited with 429, broker unavailable with 503.
- Acknowledge production webhook success **only after durable Kafka produce acknowledgement**. Never return 2xx for data merely held in memory. Use idempotent Kafka producer, `acks=all`, bounded enqueue/produce deadlines. Production guidance: RF >= 3 and min ISR >= 2; single broker dev Compose is not HA and cannot offer production durability.
- If client disconnects after a successful publish, duplicate redelivery is possible. Support optional sender-provided event ID via header or JSONPath, with documented dedup scope; do not promise exactly-once.
- Endpoint pause rejects new production requests with retryable 503. Already accepted events continue using their pinned configuration. Show copyable endpoint URL and curl example in UI.

Custom domains: expose configured public base URL; provide reverse-proxy documentation. Do not implement domain registration or certificate management in V1.

---

## 6. Central proxy registry and shared HTTP client

Proxies are first-class reusable resources; their configuration lives in one place. A selector appears on every polling source and every HTTP action (including manual tests). An inbound webhook has no proxy selection; outbound actions from it do.

Proxy fields: ID, project, display name, kind (`http`, `https`, `socks5`), host, port, credential reference (optional user/password), approved CA reference where relevant, enabled status, connect timeout, created/updated metadata. Test connectivity via an administrator-approved target URL; report DNS/connect/TLS/HTTP failure categories and duration. Show usage by sources/actions and prevent deletion while referenced. Never log credentials in proxy URLs.

`direct` explicitly sets the Go transport proxy to nil; do **not** fall back to `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, or `NO_PROXY`. Named proxy must be used as configured; no automatic direct fallback. Validate TLS for proxy and target as applicable. Implement SOCKS5 using a context-aware dialer; document DNS resolution behaviour. Pool transports by immutable proxy version and TLS policy, set bounded connections, idle timeouts, response-header timeout, overall deadline, and close idle connections on config change. Use cancellation and bounded reads. Do not leak auth headers across redirects; default to no redirects, with optional safe same-origin redirect support later.

Security: explicitly authorize target origins and proxy addresses. Direct connections validate resolved IPs and connect to the validated IP to prevent DNS rebinding. Proxy connections may perform DNS remotely, so enforce approved destination origins and require trusted proxy-side network ACLs. Deny cloud metadata/link-local endpoints and unauthorized internal networks. Do not allow templates to alter URL scheme, host or port. A proxy is not a security bypass. Configure deployment egress controls as defense in depth.

---

## 7. Event format, Kafka and retention

Both sources produce the same internal event envelope. Preserve original JSON body bytes for replay (e.g. Go `json.RawMessage`), plus sanitized metadata. Never store inbound Authorization, Cookie, proxy credentials or unrelated headers. Body secrets can still exist: label raw data as sensitive, support retention controls, restrict raw access and optionally redact specified paths before durable ingestion (with clear disclosure that redacted bytes cannot be recovered).

```json
{
  "schema_version": 1,
  "event_id": "evt_01JEXAMPLE",
  "project_id": "prj_demo",
  "source_id": "src_grafana",
  "source_type": "api_poll",
  "config_version": 3,
  "received_at": "2026-12-12T00:00:00Z",
  "correlation_id": "corr_01JEXAMPLE",
  "origin_event_id": null,
  "metadata": {"content_type": "application/json", "http_status": 200},
  "payload": {"alerts": [{"id": "A-101", "state": "firing"}]}
}
```

Use stable UUID/ULID identifiers. Each mapped array element gets a deterministic child ID derived from parent ID, mapping version and array index. A replay has its own execution ID referencing the original event; it is not a new production event by default.

| Topic | Purpose |
|---|---|
| `ingestra.raw.1d`, `.3d`, `.7d`, `.30d` | Raw payloads with topic retention tiers; default 7d |
| `ingestra.events.normalized` | Mapped records and configuration references |
| `ingestra.events.dlq` | Mapping/processing failures and safe pointers |

Raw Kafka retention is topic-level and segment-based; deletion is not exact per event. Retention tiers are immutable for an accepted event. Changing a source tier affects future events only and must not be presented as immediate deletion of old data. All sources retain raw data for a configured minimum tier in V1; users select optional external Kafka outputs (raw or mapped). External destinations do not replace the internal bus. Use source ID as raw key and project/source/entity ID for normalized records (fallback child ID for stateless data). Preserve ordering within a normalized partition as far as feasible; across source tier changes, concurrent ingestion and external event time, global ordering is not guaranteed. Define V1 state order as normalized processing order; support optional monotonic source timestamp/version to ignore stale events when supplied, and document first-seen semantics.

**Delivery model:** at-least-once. Raw consumer publishes all normalized children and only then commits raw offsets. Stable child IDs allow downstream dedup. On deterministic invalid input, write durable failure record/DLQ before committing. For transient failure, retry with bounded backoff and avoid committing past unfinished offsets. In normalized consumer, within one PostgreSQL transaction: deduplicate child/config processing ID, lock/upsert entity state, evaluate rules, create destination/action jobs, and update event metadata. Commit Kafka offset only after DB commit. Duplicate delivery must not duplicate jobs or mutate state twice. Bound worker parallelism and preserve partition commit order. Use durable PostgreSQL jobs (section 11) rather than adding a second mandatory queue implementation in V1. Kafka action topics/outbox can be a future scaling optimization; do not implement both as independent sources of truth.

---

## 8. Visual payload discovery and mapping

Frontend displays expandable JSON tree including nested objects, arrays, path, type and example value. Click/select any field, rename output, configure target type, default, required flag and masking. Support a root object or explicit record array selector (`$.data.alerts[*]`); evaluate mapping paths relative to each record. Avoid implicit Cartesian products; reject ambiguous multi-value scalar mappings unless user chooses JSON array type. Provide preview of all mapped rows up to a bounded limit, clear field errors and payload truncation indicators.

Mapping data model:

```json
{
  "record_selector": "$.data.alerts[*]",
  "entity_key": ["alert_id"],
  "fields": [
    {"path":"$.id","name":"alert_id","type":"string","required":true,"persist":true},
    {"path":"$.state","name":"alert_state","type":"string","required":true,"persist":true},
    {"path":"$.labels.severity","name":"severity","type":"string","persist":false},
    {"path":"$.labels.service","name":"service","type":"string","persist":false},
    {"path":"$.value","name":"metric_value","type":"number","persist":false}
  ]
}
```

Support string, integer, number, boolean, timestamp and JSON; explicit null vs missing; deterministic conversions; preserve integer precision (do not round large JSON IDs through float64); validate duplicate output names, invalid paths and entity keys. Required field missing, conversion failure or unexpected shape produces mapping error, visible schema drift and preserved raw event. Default applies to missing values unless configured otherwise. A zero-element array is a successful zero-record poll, not a deletion or resolution of previously seen entities. Bound recursion, payload size, extracted array cardinality and template output size. No arbitrary code execution.

Three independent data layers:

1. Raw payload: retained in internal Kafka, subject to raw policy.
2. Mapped payload: available to rules/actions and optionally to Kafka sinks.
3. Persisted payload: only explicitly selected fields sent to PostgreSQL; destination-specific mapping can select a subset. Internal rule state necessarily retains the watched fields and entity key even if no external DB sink exists; disclose this and give internal state retention controls.

Preview is side-effect-free. Use the exact same mapper in preview and production.

---

## 9. Trigger engine

Each source can have multiple triggers; a trigger has a condition group (`all` / `any`, AND/OR) and one or more actions. All matching triggers run independently. V1 uses a typed condition builder with operators: every event, equals, not equals, contains, greater/greater-or-equal, less/less-or-equal, exists, changed, changed-to, transition from/to, new entity. A flat condition group is sufficient; nested arbitrary logic can follow. Reject invalid operand types at publish time. No `eval`, user scripts or arbitrary SQL.

```json
{
  "name": "Create incident on critical alert",
  "match": "all",
  "conditions": [
    {"field":"alert_state","op":"changed_to","value":"firing"},
    {"field":"severity","op":"eq","value":"critical"}
  ],
  "cooldown_seconds": 900,
  "fire_on_first_seen": false,
  "execution_mode": "parallel",
  "actions": ["act_incident", "act_notification"]
}
```

State identity: `(project_id, source_id, state_generation, entity_key)`; use canonical composite key encoding, not string concatenation susceptible to collisions. A publish that changes key semantics or watched-field type incompatibly requires explicit state-generation reset. Compatible changes can retain state. Under DB lock read old state, evaluate all triggers against the same old/new pair, then update state even when no rule matches. `changed` and transitions do not fire on first observation by default. `new_entity` explicitly fires on first observation. `equals` fires on every matching event unless cooldown/dedup suppresses it. Missing fields do not count as explicit null; invalid comparisons should be false or mapped validation failures per documented operator rules. Require entity key for stateful operators. Cooldown scope is trigger plus entity (or source for stateless rules); enforce atomically, record suppressed reason, and update only when an execution is enqueued. Track previous/current values, matched rules, skipped reasons and configuration version. State expiry means a later observation may be first-seen again; document this.

Dedup: distinct from state-change detection. Optional stable upstream event ID/selected dedup key with configurable finite window; avoid hashing all payloads by default because identical legitimate events may be different business events. Dedup suppresses downstream processing but does not erase the fact of accepted ingress.

---

## 10. HTTP actions: one or many per trigger

Each action has name, method GET/POST/PUT/PATCH/DELETE, fixed-origin URL, query params, headers, optional JSON body template, authentication credential reference, proxy selection, timeout, success status policy, retry policy, optional response capture and stable idempotency header. Inbound mappings can be inserted into request fields via safe variable references (`{{event.alert_id}}`, `{{event.service}}`) with correct type-preserving JSON serialization and URL escaping. Prefer structured JSON templates with literal and field-ref nodes; do not perform unsafe raw string interpolation. Do not allow template references to arbitrary environment variables, secrets, file system or other action responses. URL path/query placeholders only; fixed approved origin. Show rendered redacted request preview.

Example actions:

```json
[
  {
    "id":"act_incident", "name":"Create incident", "method":"POST",
    "url":"https://incident.example.com/api/incidents",
    "proxy_ref":"proxy_internal", "credential_ref":"cred_incident",
    "body":{"alert_id":"{{event.alert_id}}","state":"{{event.alert_state}}"},
    "timeout_seconds":10, "max_attempts":3,
    "idempotency_header":"Idempotency-Key"
  },
  {
    "id":"act_notification", "name":"Notify application team", "method":"POST",
    "url":"https://notifications.example.com/api/send",
    "proxy_ref":"direct", "credential_ref":"cred_notification",
    "body":{"service":"{{event.service}}","severity":"{{event.severity}}"},
    "timeout_seconds":10, "max_attempts":3
  }
]
```

Parallel is default: actions independently queued, tracked, retried; failure in one does not repeat successful siblings. Sequential is optional V1/P1: execute in order, only advance after terminal previous result; explicit stop/continue-on-failure policy, no response chaining or branching. Store sequence progress durably. A dry run evaluates mapping/rules and renders actions without any network call or persistent state mutation. Live test is a separate explicit action and is labeled as potentially side-effectful. Optional response capture is redacted, bounded and expires; no automatic re-ingestion. Use least-privilege credentials and do not forward incoming auth headers.

---

## 11. Destinations, durable jobs, retry and replay

Independent destination bindings per source, unconditional or simple mapped-field condition. A failing trigger does not block database persistence; a failing destination does not block other destinations or ingestion. Each output has independent health, concurrency limit and retry state.

- **External Kafka:** connection registry with bootstrap servers, TLS/SASL credential references, approved topic, key mapping, raw or selected mapped payload. Verify connectivity and permissions on test; do not auto-create arbitrary external topics. Raw output runs once per parent event (including arrays), normalized output once per mapped child. Raw route is scheduled using a separate idempotent job creation path from raw processing, not repeated per child. Kafka delivery can duplicate after ambiguous acknowledgements; preserve stable event ID for consumers.
- **External PostgreSQL:** connection registry, TLS, existing schema/table/column allowlists from introspection, insert or upsert. Use parameterized values, validated/quoted identifiers; no user-supplied SQL. For upsert, require verified unique key and explicit selected columns. Append can duplicate unless destination supports unique event-ID constraint; recommend it. No automatic external DDL. Ingestra's internal managed state uses JSONB independently of sink configuration.
- **HTTP/AI:** selected-field payload via common HTTP action executor. No dedicated AI orchestration; let users configure ordinary requests. Do not implicitly send full raw payload to external AI services.

**Job store:** PostgreSQL durable jobs with unique dedup key `(processing_id, binding_or_action_id)`, status `pending/running/retry_wait/succeeded/failed/dead_letter/cancelled/skipped`, attempt count, next attempt timestamp, lease expiry/token, config version, sanitized failure category, and correlation IDs. Use `FOR UPDATE SKIP LOCKED` claims, bounded leases, conditional updates and lease recovery. Store minimized immutable input needed to reconstruct action; expire with job history policy. Each attempt has a separate log. Dispatch outside transactions. A timeout after remote success is ambiguous; retry only per configured policy. Stable idempotency key across retries for same logical action; do not claim exactly-once external side effects. Default retries for network failures, 408, 429 and 5xx, with exponential backoff, jitter, capped valid Retry-After and attempt ceiling. Default no automatic retry on other 4xx; unsafe methods with no known idempotency support require explicit retry opt-in. Retry does not repoll source or rerun rule evaluation. Backpressure: global and destination/proxy limits; pause saturated work, alert on backlog, avoid infinite in-memory queues.

**Replay:** event explorer can retrieve raw by topic/partition/offset while retained. Implement exact offset verification, no accidental next-record substitution; return an explicit expired/unavailable state. Provide (a) preview with original config, (b) preview with latest config, (c) retry failed action only. P1 production replay may apply an explicit chosen config with independently enabled database/Kafka writes and HTTP actions. Default replay is isolated, does not mutate live state or write external destinations, and uses separate replay ID. An operator must explicitly confirm any side effects; log all replays, cap batch size and rate. Do not retry a succeeded action by default. Explain that after raw retention expiry replay is impossible unless external archive exists; no archive in V1.

---

## 12. Persistence model and lifecycle

Use versioned SQL migrations; foreign keys and scoped IDs; timestamps in UTC; indexes for due work and event explorer. Proposed tables (combine/split as justified):

| Table | Purpose |
|---|---|
| users, projects, project_members | Auth and access scope |
| sources, source_versions | Draft, active and immutable pipeline snapshots |
| proxies, proxy_versions, credentials | Reusable network resources and encrypted secrets |
| connections, destinations | External sink definitions and credential refs |
| mappings, triggers, trigger_actions | Draft definitions or normalized snapshot components |
| poll_schedules, poll_executions | Due times, leases and poll history |
| event_index, event_children | Raw locator, metadata, mapped record summary and status |
| processed_events | Durable idempotent processing ledger |
| entity_state, trigger_state | Previous/current watched fields, cooldown |
| delivery_jobs, delivery_attempts | Durable async execution, retries and execution history |
| capture_sessions, sample_payloads | Bounded temporary capture |
| replay_runs, audit_logs | Replay provenance and configuration audit |

Use JSONB for flexible config and selected state; do not create a table per user source. Store raw payload only in Kafka (apart from explicit bounded sample capture); avoid copying all raw payloads to PostgreSQL. Event index stores project/source/event/parent/entity identifiers, config version, Kafka locator, timestamps, status, and optionally explicitly indexed non-sensitive mapped fields. Partition or batch-clean high-volume history tables by time. Bound history retention, processed ID ledger retention and state expiry; dedup ledger must cover maximum expected replay/redelivery horizon. Do not delete versions referenced by retained events/jobs. Provide admin visibility into retention cleanup and storage size. At high EPS per-event PostgreSQL writes may bottleneck; benchmark rather than claim unlimited throughput.

---

## 13. Management API contract

Use `/api/v1` authenticated JSON endpoints, consistent errors (`code`, `message`, `request_id`, optional validation details), bounded cursor pagination, UTC timestamps and optimistic concurrency for draft updates. Provide OpenAPI spec. Names below are baseline; document deviations.

| Method / path | Purpose |
|---|---|
| POST `/api/v1/auth/login`, `/logout` | Session management |
| GET/POST `/api/v1/projects` | Project list/create |
| GET/POST `/api/v1/projects/{p}/sources` | Source list/create |
| GET/PATCH `/api/v1/projects/{p}/sources/{s}` | Inspect/update draft |
| POST `.../sources/{s}/test` | Explicit manual HTTP request |
| POST `.../sources/{s}/capture` | Create capture session |
| POST `.../sources/{s}/mapping/preview` | Pure mapping preview |
| POST `.../sources/{s}/triggers/preview` | Pure trigger evaluation |
| POST `.../sources/{s}/publish` | Validate and atomically activate version |
| POST `.../sources/{s}/pause`, `/resume` | Lifecycle |
| GET/POST `.../proxies`, `.../credentials`, `.../connections` | Reusable resources |
| POST `.../proxies/{id}/test` | Approved connectivity test |
| GET `.../events`, `.../events/{id}`, `.../events/{id}/raw` | Event explorer / authorized raw view |
| GET `.../poll-executions`, `.../delivery-jobs` | Execution history |
| POST `.../delivery-jobs/{id}/retry` | Retry eligible failed job |
| POST `.../events/{id}/replay` | Preview / explicit replay |
| GET `.../overview`, `.../audit-logs` | Dashboard, audit |
| GET `/healthz`, `/readyz`, `/metrics` | Operational endpoints; restrict metrics exposure |

`...` means `/api/v1/projects/{p}`. Add PATCH/DELETE to resource endpoints with safe reference checks. Source draft may contain mappings, triggers and destinations in one API document to simplify atomic publication. Management API cannot serve public ingestion on the same path namespace. Add authz tests for resource ID guessing across projects.

---

## 14. Frontend requirements

Build an infrastructure-oriented dashboard with light/dark themes, keyboard accessible controls, responsive desktop-first layout, loading/empty/error states and real server data. No mock numbers in production views. Keep all core flows usable without CLI or hand-editing JSON.

| Screen | Primary functions |
|---|---|
| Overview | Traffic, acceptance, processing, actions, latency, failures, backlog, source health |
| Sources | Create poll/webhook, active/paused state, edit draft/publish, test/capture, versions |
| Source builder | Request editor or custom endpoint, sample JSON tree, mapping, persistence, trigger editor, review |
| Proxies | Central create/edit/test/disable, usage list |
| Credentials | Create/rotate/test where supported, masked metadata only |
| Destinations | Kafka/PostgreSQL connections and bindings |
| Triggers | Conditions AND/OR, multiple HTTP actions, action-specific proxy dropdown, dry-run |
| Event explorer | Filter by source/time/event/entity/status; raw and mapped tabs; timeline; replay |
| Executions | Poll history, delivery attempts, HTTP code, proxy, timing, retry/dead letter |
| Settings | Users, projects, limits, retention, audit, config import/export (P1) |

Use explicit distinction between accepted, mapped, trigger matched and delivered. An accepted event is not necessarily processed successfully. Show per-action outcomes even if siblings succeeded. Use cursor-based server filtering rather than fetching all events. Poll dashboard data at a modest refresh interval; SSE for sample capture/event updates is P1, polling works for initial release. Redact secret-bearing headers and sensitive values in previews. Raw viewer is restricted to authorized operators, with access audit. UI should warn about publishing config changes, state resets, destructive endpoints, non-idempotent retries, and replay side effects.

---

## 15. Observability

Expose low-cardinality Prometheus counters/histograms/gauges for received/accepted/rejected requests, poll results, mapping results, trigger matches/suppression, jobs/attempts/results, retry backlog, DLQ, Kafka produce latency, end-to-end latency, worker queue size, scheduler due lag, DB pool and consumer lag (when observable). Do not label metrics with event IDs, raw URLs, entity IDs or unbounded user data; source-level details via DB index/aggregates or bounded labels. Use structured logs with event_id, source_id, config_version, processing_id, job_id, correlation_id and error category, no raw body by default. Trace across Kafka via sanitized propagation headers; distinguish network and queue latency where feasible. `/healthz` liveness should not depend on downstream systems; `/readyz` reflects dependencies needed for that process role. Downstream sink failure must not make receiver unready if Kafka and required config access remain healthy.

Dashboard reads bounded aggregate queries / rollups. Document metric definitions and sample Grafana queries. Provide example event timeline with ingestion, mapping, state evaluation, destination/action attempts, durations and statuses. Failure reasons must be actionable (auth, rate limit, TLS, timeout, schema drift, broker, DB, policy, etc.).

---

## 16. Security and privacy baseline (P0)

- Bootstrap admin via secret/env or one-time setup; no default password. Use Argon2id or bcrypt, secure HttpOnly/SameSite cookies, CSRF protection for cookie-authenticated mutations, login rate limit, session expiry. Admin manages users/proxies/credentials; operator manages authorized sources, views raw and confirms tests/replay; viewer reads sanitized status only. Enforce server-side; do not rely on UI hiding controls.
- Encrypt credentials at rest with authenticated encryption (AES-GCM or equivalent); master key from mounted secret/environment, not PostgreSQL; unique nonce per encryption, key identifier and version; never return plaintext after creation. Document rotation and encrypted backups. Secret references only in exports, logs and event metadata.
- TLS validation enabled for outbound targets and proxies. Approved custom CA allowed; no insecure TLS skip option for V1. Terminate inbound TLS externally for self-hosted production; secure cookie mode on by default outside explicit local dev.
- SSRF protection as section 6; authorization also applies to Kafka/DB connection hosts, tests, proxy test destinations and capture. Reject credentials in user URLs, unsupported schemes, private ranges unless explicitly allowed, unauthorized redirects and cloud metadata. Restrict configured proxies with ACLs. Document that application checks complement network enforcement.
- Bound body bytes, expanded decompressed size, field depth, record count, response size, template output, job attempts, connection pools, concurrency, capture TTL and history. No dynamic code execution, unsafe SQL or shell interpolation.
- UI treats payload content as untrusted text; no raw HTML injection. Apply appropriate CSP/security headers. Do not expose broker/DB ports publicly in production. Avoid broad container capabilities; run non-root.
- Audit sensitive operations: publish, pause, config change, secret/proxy change, raw view, live test, replay, retry. No actual secret values. Redaction rules do not magically remove arbitrary secrets in unstructured payloads; document data classification and retention risks.
- Provide threat model in `docs/security.md`, including trusted admin assumption, public webhook exposure, outbound HTTP abuse, proxy/DNS behaviour, duplicate side effects, and raw data retention.

---
## 17. Local deployment and developer experience

Provide a Docker Compose configuration with Kafka (KRaft, one broker for dev), PostgreSQL, migration job, Ingestra server/UI and worker. Use health checks, named volumes, pinned image tags, explicit ports, graceful shutdown and dependency startup ordering. Serve the built UI from the server or a documented same-origin reverse proxy. Include `.env.example` with placeholders, a safe local bootstrap script, and commands such as:

```bash
make dev          # start required local dependencies / services
make migrate      # apply database migrations
make test         # unit tests
make integration  # real Kafka + PostgreSQL + local HTTP mocks
make lint         # backend/frontend format and lint checks
make build        # compile backend and frontend
```

Document exact commands supported by the implementation; no fictitious make targets. Provide instructions for Apple Silicon (arm64) and Linux (amd64) where supported. Include examples of reverse proxy setup, external Kafka and PostgreSQL connection, backup/restore of config DB and encryption key, disk sizing, broker durability settings and upgrading schema safely. No exposed real secrets or sample customer domains required.

## 18. Performance and reliability targets

These are proposed validation targets, not guaranteed performance or measured results. Establish test hardware, broker count, replication, payload size and workload before reporting results.

| Metric | Target |
|---|---|
| Sustained webhook ingestion | 1,000 events/s with 2 KB JSON payload |
| Stretch throughput | 5,000 events/s, subject to benchmark |
| p99 ingestion acknowledgement | <50 ms under documented baseline conditions |
| Configured webhook endpoints | 1,000 |
| Active polling sources | 100 |
| Minimum polling interval | 5 seconds |
| Default maximum payload | 1 MiB, configurable within broker limits |
| Delivery guarantee | At-least-once; explicit duplicate handling |
| Runtime configuration | Publish/pause without service restart |

Use a realistic replication configuration for production benchmarking. Report accepted vs mapped vs delivered rates, broker/DB saturation, queue lag, error rate, latency percentiles and resource usage. Do not treat a fast receiver with an unbounded processing backlog as end-to-end success. At 1,000 events/sec * 2 KB * 7 days * RF 3, raw Kafka storage alone is approximately 3.63 TB before compression, metadata, other topics and free-space headroom. Configure Kafka producer/broker/topic message-size settings consistently with max body plus envelope overhead. Consider event index and job history write amplification and TTL costs. Test graceful shutdown: stop intake/claims, finish bounded in-flight work, commit only safe offsets, recover unfinished leases on restart.

## 19. Implementation milestones (build in this order)

P0 = required for usable V1. P1 = desirable before public release but may be deferred transparently if needed. Do not postpone security/durability P0 controls merely to complete a UI feature. A local dev proof of concept may use clearly documented restricted configuration before full release hardening.

| Milestone | Deliverables | Acceptance gate |
|---|---|---|
| M0 — Foundation | Repository, pinned dependencies, Compose, migrations, basic auth/project scope, API/worker health, CI skeleton | Fresh clone can build and run; health checks pass; no default production credentials |
| M1 — Vertical slice | Reusable direct + HTTP proxy, credential refs, scheduled GET source, manual test, raw Kafka, basic mapper, entity state, one change trigger, two HTTP actions, real execution trace | Mock API changes normal → firing; exactly one logical trigger with two jobs; named-proxy call and direct call independently verified; repeated firing doesn't generate another job |
| M2 — Webhook ingress | Dynamic paths, auth, limits, capture, pause/publish, retention tiers, raw index | Create a route in UI/API without restart; broker ACK before 2xx; no 2xx when Kafka unavailable; capture does not trigger actions |
| M3 — Full mapping and rules UI | JSON tree, record arrays, typed mapping, persistence selectors, required/default fields, AND/OR, transition/new entity, cooldown, dry-run | UI-only source authoring; preview equals production mapping; missing required field visible as schema drift |
| M4 — Destinations and robust delivery | External Kafka and PostgreSQL insert/upsert, job leases/recovery, independent retries, full proxy protocols including SOCKS5 and HTTPS, per-action headers/auth/templates | Sink outage doesn't block raw intake; failed action retry doesn't repeat successful siblings; correct selected columns and payloads |
| M5 — Observability and replay | Dashboard, event explorer, exact raw offset lookup, retry/DLQ, isolated replay, config versions and audit, metrics | One correlation ID reveals whole lifecycle; expired raw event indicated; preview replay has no effects; historical config retained |
| M6 — Hardening and release | Security review, authz/SSRF tests, load tests, retention cleanup, backup docs, example integrations, reproducible builds | P0 acceptance tests pass, limitations documented, install from clean environment works |
| M7 — P1 polish | Sequential actions, import/export, SSE, explicit side-effectful replay, richer transformations/health charts | No regressions; optional feature flags documented; do not block core release on optional polish |

M1 should use the Grafana-like example below and minimal but real configuration UI; use mock alert endpoints rather than depending on a real Grafana instance. After M1, every new feature should be exercisable through both a tested backend API and the relevant frontend screen. The earlier rough schedule of 12–16 weeks is an indicative solo prototype estimate, not a requirement for Codex or a delivery commitment.

## 20. Reference end-to-end scenarios

### Scenario A: Poll alerts and execute two actions

1. Start a local mock alerts API, an HTTP proxy with request capture, a mock incident API and a mock notification API.
2. Configure named `internal-proxy` with optional proxy credentials. Define two separate API credentials (synthetic values).
3. Create poll source: GET `/alerts`, interval 5 seconds, proxy `internal-proxy`, raw retention 7d.
4. Test request and display actual JSON response in tree; no action occurs.
5. Select `$.data.alerts[*]` as array selector. Map `id` to `alert_id`, `state` to `alert_state`, severity/service to mapped fields. Persist only `alert_id` and `alert_state` in configured DB sink.
6. Entity key = `alert_id`. Trigger = `alert_state changed_to firing AND severity eq critical`, first-seen false. Add two POST actions: incident via named proxy, notification via explicit direct connection.
7. Publish. Mock serves `normal`, then `firing`, then repeated `firing`, then `resolved`. Only the transition into firing creates the configured actions; resolution updates state without firing this particular trigger.
8. Make notification mock return 503 then 200. Confirm retry is governed by its policy, incident action remains successful, and no extra poll/trigger is required. Confirm the correct proxy logs each routed request, including no proxy use for direct.
9. Inspect trace, selected persisted columns, raw event and versions. Dry-run replay shows result but makes no downstream calls.

Sample payload:

```json
{
  "status": "success",
  "data": {
    "alerts": [
      {"id":"A-101","state":"normal","labels":{"service":"payments","severity":"critical"},"value":"95.2"},
      {"id":"A-102","state":"normal","labels":{"service":"orders","severity":"warning"},"value":"75.0"}
    ]
  }
}
```

### Scenario B: Webhook callback pipeline

Create `POST /webhooks/whatsapp/delivery`, use synthetic API-key auth, send a test sample, map `messageId`, `status`, `timestamp` to selected fields, choose `message_id` entity key. Configure raw Kafka output, PostgreSQL upsert and a trigger for `status == FAILED` calling a mock classification/AI endpoint with only message ID and error code. Publish. Send events with unique sender IDs and verify duplicate suppression, raw retention, correct routing and the event explorer. Use a synthetic message ID and redacted phone number; do not use employer/customer payloads.

```json
{
  "messageId": "MSG-DEMO-001",
  "status": "FAILED",
  "timestamp": "2026-12-12T00:00:00Z",
  "errorCode": "DEMO_TIMEOUT",
  "recipient": "REDACTED"
}
```

## 21. Mandatory automated acceptance tests

Cover happy paths, edge cases, failures and restart behavior. Use isolated local dependencies with deterministic fake upstreams and short configurable retry intervals.

| Area | Test |
|---|---|
| Poll | Sample request does not activate source; pause stops scheduling; overlap prevented normally; 429 honors bounded Retry-After; invalid response visible |
| Webhook | Valid auth, unauthorized, malformed JSON, payload too large, route conflict, rate limit, pause, Kafka unavailable; never ACK before broker success |
| Proxy | Named proxy actually sees requests; direct bypasses deliberately set host proxy env; disabled/missing proxy fails closed; TLS/credential errors surfaced; no direct fallback |
| Mapping | Nested fields, arrays, numeric precision, timestamp conversion, null vs missing, duplicate names, required failures, bounds, preview parity |
| Trigger | AND/OR, typed comparisons, first-seen policy, repeated values, change transition, entity separation, cooldown, concurrent duplicate child processing |
| Actions | Two independent actions use correct proxies, headers and rendered values; retry only failed action; stable idempotency key; no arbitrary URL origin interpolation |
| Destinations | Correct subset, verified upsert key, raw once per parent, mapped once per child, sink outage isolated; SQL injection attempts rejected |
| Recovery | Kill worker between DB commit and Kafka offset commit; no duplicate logical jobs; expired leases recovered; retry ambiguity documented |
| Replay | Exact original event lookup; expired offset rejected; original/latest preview; no live state mutation or HTTP calls by default |
| Config | Atomic publish; immutable version; pinned historical processing; invalid/missing references rejected; concurrent draft update conflict |
| Auth/security | Project access isolation, raw-view role restrictions, secret masking, SSRF/redirect/DNS policy, prohibited origins, XSS payload treated as text, CSRF protections |
| Observability | Trace links parent/child/job/attempt; status counters accurate; dashboard shows actual data; no secret leakage in logs/metrics |
| Deployment | Clean Compose startup, migration idempotence, persistence across restart, graceful shutdown, documented restore procedure |

### Definition of done for V1

A user can deploy from documented commands, log in, configure a proxy and credential, create an API poll or webhook, capture actual JSON, select and map fields, select Kafka/DB persistence, define a conditional/state-change trigger, configure multiple outbound HTTP actions with independent direct/proxy settings, preview without side effects, publish, inspect real events and failures, and retry failed actions. P0 security and recovery tests pass. No code deployment is needed to onboard or edit a source. All known limitations and deferred P1 features are explicit in the release notes. Do not label this enterprise-production-ready until security and workload-specific validation have actually occurred.

## 22. Documentation and release deliverables

- `README.md`: what Ingestra is, quick start, prerequisites, demo flow, architecture summary and limitations.
- `docs/openapi.yaml`: implemented management API contract, examples and error codes.
- `docs/architecture.md`: event lifecycle, data plane/control plane, ordering, transactions, retry, retention and replay semantics.
- `docs/security.md`: threat model, authentication, proxy egress controls, credential encryption, privacy, hardening checklist.
- `docs/examples/`: synthetic polling/alert and webhook/callback configurations, mock services and curl examples.
- `docs/implementation-status.md`: milestone checklist, test results, unresolved issues, next executable work.
- `docs/adr/`: material architecture choices and changes.
- Compose, migrations, test fixtures, CI, reproducible builds and sample metrics queries.

Do not assume the project is open source until the owner chooses a license. Use appropriately licensed dependencies and document their licenses. The name Ingestra and domain availability are not verified. Do not use employer code, customer records, credentials or internal infrastructure in the project.

---

## 23. Decisions made in this specification

These are proposed choices that the owner may revise: Go + React/Vite, Kafka as required internal bus, PostgreSQL for config/state/index and durable delivery jobs, project-scoped self-hosted model, JSON-only V1, fixed-origin outbound URLs, 5-second minimum polling, default 7-day raw retention tier, stateful first-seen suppression by default, parallel actions by default, safe replay without side effects, no integrated domain management. PostgreSQL durable jobs deliberately replace the earlier proposed Kafka pending/retry topics to simplify atomic state + action enqueueing; Kafka remains the core raw/normalized streaming layer. The performance targets and architecture have not yet been implemented or benchmarked. Full customer demand, branding and licensing are not validated by this engineering specification.

**Design principle:** No new application code or deployment should be necessary to onboard a new webhook path, API poll, field mapping, proxy, trigger or supported destination.
