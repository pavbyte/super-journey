# Ingestra

Self-hosted event ingestion, transformation, persistence and trigger gateway.

Configure API polls or dynamic webhooks, map JSON fields, evaluate stateful rules, and run multiple HTTP actions with independent proxy routing — without redeploying receivers.

> Working name; not a cleared trademark. Not open-sourced until a license is chosen.

## Quick start (local)

Use Docker Compose v2. This is a development stack with loopback ports, plaintext brokers and `DEV_MODE=true`.

```bash
cp .env.example .env
# Set BOOTSTRAP_ADMIN_PASSWORD, SESSION_SECRET and ENCRYPTION_KEY before first use.
docker compose --env-file .env -f deployments/docker-compose.yml up -d --build
```

Open http://localhost:8080 and sign in with `BOOTSTRAP_ADMIN_USER` / `BOOTSTRAP_ADMIN_PASSWORD`.

Send webhooks to `http://localhost:8081/webhooks/{projectID}/{suffix}`. The server uses `PUBLIC_WEBHOOK_BASE_URL` to generate URLs. When deploying behind a reverse proxy, set it to the public HTTPS origin and route `/webhooks/` to **ingest**, not the UI server.

## Host development and platform integration

Use Go 1.27.3+, Node 22 with npm, and Compose. This is an alternative to running the full stack above. Host processes can reach the test suite's loopback mocks; containers cannot. From the repository root, load the same trusted, shell-compatible `.env` in **each** terminal:

```bash
set -a; . ./.env; set +a
```

1. Run `make dev` to start platform Postgres and Kafka, wait for health and migrate. Run `make build` to build the UI and binaries.
2. In separate terminals run `make server`, `make ingest`, `make core`, `make apicaller` and `make mocks`.
3. Run `make integration` (`INGESTRA_LIVE=1 go test ./tests/integration/ -count=1 -timeout 240s -v`). Use a disposable local stack: tests create projects, sources and jobs.

## Try customer infrastructure (BYO)

Start the second Postgres and Kafka alongside either setup:

```bash
docker compose -f deployments/docker-compose.yml --profile byo up -d --wait byo-postgres byo-kafka
```

In a new project's infrastructure settings, choose BYO. Use the addresses reachable **from the application processes**, not the browser:

- Compose apps: Postgres host `byo-postgres`, port `5432`; Kafka `byo-kafka:9092`.
- Host apps: Postgres host `127.0.0.1`, port `5433`; Kafka `127.0.0.1:39092`.
- Both: database, username and password each `tenant`; disable both TLS options for this local demo, leave SASL and CA blank, use `ingestra.` as the topic base.

Test the connection, apply and migrate, then wait for `ready` before publishing. The database is dedicated to one project. Do not run `make migrate` against it. Switching storage does not copy data; pause published sources and drain deliveries first. See [ADR 0003](docs/adr/0003-tenant-infrastructure.md).

### BYO integration tests

For the full webhook → Kafka → HTTP test, keep the **host** stack and mocks running, with `DATABASE_URL` pointing to the platform database. Create a **fresh empty database per run** on the second instance. The test claims it for its project and leaves it for inspection:

```bash
db="pipeline_$(date +%s)"
docker compose -f deployments/docker-compose.yml --profile byo exec -T byo-postgres createdb -U tenant "$db"
BYO_DATABASE_URL="postgres://tenant:tenant@127.0.0.1:5433/$db?sslmode=disable" \
BYO_KAFKA_BROKERS=127.0.0.1:39092 make integration-byo
```

The target sets `INGESTRA_LIVE=1 INGESTRA_BYO_LIVE=1` and runs `go test ./tests/integration/ -run '^TestBYO_' -count=1 -timeout 240s -v`. The test and application both connect to the supplied addresses.

For just the router test, only the two BYO dependencies are needed:

```bash
make integration-router
# Equivalent:
TENANCY_TEST_PG='postgres://tenant:tenant@127.0.0.1:5433/tenant?sslmode=disable' \
TENANCY_TEST_KAFKA=127.0.0.1:39092 \
go test ./internal/tenancy -run '^TestRouterIntegration$' -count=1 -timeout 240s -v
```

This test checks platform routing, BYO provisioning, isolation and switching. It creates and drops temporary control and tenant databases on the supplied instance (`CREATE DATABASE` required), and leaves project-specific topics on the supplied broker. Use disposable endpoints only. It is not an end-to-end HTTP delivery test.

## Make targets

| Target | Purpose |
|---|---|
| `make build` | Build web + Go binaries into `bin/` |
| `make test` | Unit tests |
| `make migrate` | Apply SQL migrations |
| `make lint` | `go vet` + frontend build |
| `make integration` | Scenario A, webhooks and authorization against the running host stack |
| `make integration-byo` | Live BYO pipeline and isolation checks |
| `make integration-router` | Router integration against disposable BYO dependencies |
| `make mocks` | Run local mock APIs/proxy |
| `make dev` | Start Postgres + Kafka and migrate |

## Demo flow (Scenario A)

1. Start mocks (`go run ./tests/mocks`).
2. Create HTTP proxy `127.0.0.1:18888` and two synthetic credentials.
3. Create poll source GET `http://127.0.0.1:18080/alerts` via named proxy, interval 5s.
4. Send test request — inspect JSON; no actions fire.
5. Publish mapping/trigger/actions (critical `changed_to firing` → incident via proxy + notification direct).
6. Flip mock state `normal → firing → firing → resolved` via `POST /control/state`.
7. Observe one logical trigger producing two jobs; retries only on failed notification.

## Architecture

See [docs/architecture.md](docs/architecture.md). Stack: Go/Chi, React/Vite, PostgreSQL, Kafka (KRaft).

## Security

See [docs/security.md](docs/security.md). Never commit `.env` secrets. No default production password.

## Status

See [docs/implementation-status.md](docs/implementation-status.md).

## Limitations (V1)

- JSON/HTTP only; no OAuth refresh, DAGs, or custom domains
- Single-broker Kafka in local Compose is not HA
- External Kafka/PostgreSQL destinations and full replay land in later milestones
