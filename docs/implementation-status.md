# Implementation status

Last updated: 2026-12-14

## Milestone checklist

| Milestone | Status | Notes |
|---|---|---|
| M0 — Foundation | **Done** | Monorepo, pinned deps, Compose (Postgres 16.6 + Kafka 3.8.1), migrations, bootstrap auth, health/ready/metrics, CI, Makefile |
| M1 — Vertical slice | Integration scenario | Poll → Kafka raw → map → state/`changed_to` → two HTTP jobs (proxy + direct), retries, UI |
| M2 — Webhook ingress | Integration scenario | Dynamic `/webhooks/{projectID}/{suffix}`, API key/bearer/HMAC, size limits, pause→503, Kafka ACK before 2xx, capture without actions |
| M3 — Mapping/rules UI | **Partial** | Structured source builder, tree-to-field selection, trigger/action editors and previews; drift display deferred |
| M4 — Destinations / delivery | **Partial** | Connections + destination registry APIs; HTTP actions/jobs robust; external PG/Kafka sink executors still thin |
| M5 — Observability / replay | **Partial** | Overview, events/jobs/attempts, Prometheus `/metrics`, isolated replay preview; exact raw offset fetch deferred |
| M6 — Hardening / release | **Partial** | SSRF baseline, AES-GCM secrets, audit logs, retention cleanup, authz smoke test; load tests not run |
| M7 — P1 polish | Not started | Sequential actions, SSE, import/export, side-effectful replay |

## Verification after the process split

On 2026-12-16, poller acceptance produced six events with vendor connect offline on a disposable stack. After acceptance stopped, vendor connect delivered all four pending jobs with no additional polls. Scenario A passed, including proxy delivery and retry after HTTP 503.

Use the [local setup and disposable database instructions](../README.md). Live tests require a running host stack and the local HTTP mocks.

```bash
make test
make build
make integration         # host stack + mocks
make integration-router  # disposable second Postgres and Kafka
make integration-byo     # host stack + mocks + fresh BYO database and broker settings
```

Verified on 2026-12-14 with separate server, ingest, core and apicaller processes: Scenario A, webhook ACK/auth and HMAC, missing-project rejection, BYO webhook-to-HTTP delivery, platform row isolation, switch guards and router recovery. The live test used separate Kafka brokers and distinct databases on one disposable Postgres instance. Go race tests and vet, six frontend contract tests, lint and production build passed. Browser interaction and production TLS/SASL were not exercised.

## Implemented capabilities

- Control plane REST under `/api/v1` with session cookies
- Credentials encrypted at rest (AES-GCM); never returned plaintext
- Proxies CRUD; `direct` ignores `HTTP_PROXY`/`HTTPS_PROXY`
- API poll scheduler with Postgres leases; manual test without side effects
- Webhook ingress with durable Kafka produce before success ACK
- Shared mapper for preview + production; entity state + typed triggers
- Durable delivery jobs with Kafka receipt gating and independent retries per action
- Project infrastructure settings: managed defaults or encrypted customer Postgres/Kafka bindings; switching does not transfer history
- React dashboard: login, overview, infrastructure, sources/proxies/credentials, JSON tree, events/jobs
- Capture samples, replay preview (no side effects), connections/destinations registry
- Retention cleanup for samples/sessions/history

## Known limitations

- External PostgreSQL/Kafka destination **executors** are separate from BYO infrastructure and not fully wired
- SOCKS5 dialer not implemented (schema accepts kind)
- Exact Kafka offset raw body fetch for replay not implemented (locator stored; preview uses samples/children)
- Required-field drift display and destination column selection remain incomplete
- Rate limiting / IP allowlists for webhooks incomplete
- Load/benchmark suite (`tests/load`) not executed
- `DEV_MODE=true` allows private network targets for local mocks
- Admin bootstrap has global project access; hard multi-tenant isolation is out of V1 scope

## Next executable work

1. Wire external Postgres upsert and Kafka produce using connection registry
2. Implement exact offset raw fetch + expired/unavailable responses
3. Add required-field drift display and destination column selection
4. Add k6 load script skeleton and document hardware assumptions
5. Expand authz tests for operator/viewer roles once role management UI exists

## Local run reminder

```bash
make dev
go run ./tests/mocks          # :18080 alerts, :18081 incident, :18082 notify, :18888 proxy
# separate terminals, with the same environment:
make server                  # :8080
make ingest                  # :8081
make core
make acceptance              # Poller acceptance
make vendorconnect           # Vendor connect
# login admin / value of BOOTSTRAP_ADMIN_PASSWORD
```
