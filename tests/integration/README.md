# Live integration tests

Run from the repository root against **disposable development services only**.
These tests do not start services. Without `INGESTRA_LIVE=1` they skip before
connecting or logging in. Keep opt-ins scoped to a single command.

The control API, webhook ingress and pipeline processes must already be running
with the same platform configuration. Use `DEV_MODE=true` for local endpoints.
The tests use `INGESTRA_BASE_URL` for login and project administration and append
the source suffix to the project's `GET /infra` `webhook_base_url` (normally
`http://localhost:8081/webhooks/{projectID}`). This URL must work from the test host.
Use the bootstrap credentials for the running server:

```sh
export INGESTRA_BASE_URL=http://127.0.0.1:8080
export BOOTSTRAP_ADMIN_USER=admin
export BOOTSTRAP_ADMIN_PASSWORD='replace-with-your-local-admin-password'

INGESTRA_LIVE=1 go test -count=1 -v ./tests/integration -run '^(TestWebhook_|TestProjectIsolation)'
INGESTRA_LIVE=1 go test -count=1 -v ./tests/integration -run '^TestScenarioA_'
```

Scenario A uses the existing `tests/mocks` services: alerts
(`MOCK_ALERTS_URL=http://127.0.0.1:18080`), incidents (`:18081`),
notifications (`:18082`) and proxy (`MOCK_PROXY_HOST=127.0.0.1`, port 18888).
Run serially: the test changes the shared alert state and notification failure count.
Tests create projects, credentials and sources; they do not delete those records.

## BYO isolation and switch guard

Provide the actual platform Postgres URL and a **fresh empty dedicated database
per run**, already created with schema creation privileges. Use a local plaintext
Kafka listener without SASL. Both test and service processes must be able to reach
the same database hosts, brokers and incident mock. Example for an existing
empty database named `ingestra_byo_01`:

```sh
INGESTRA_LIVE=1 INGESTRA_BYO_LIVE=1 \
DATABASE_URL='postgres://ingestra:ingestra@localhost:5432/ingestra?sslmode=disable' \
BYO_DATABASE_URL='postgres://ingestra:ingestra@localhost:5432/ingestra_byo_01?sslmode=disable' \
BYO_KAFKA_BROKERS='localhost:29092' \
MOCK_INCIDENT_URL='http://127.0.0.1:18081' \
go test -count=1 -timeout=5m -v ./tests/integration -run '^TestBYO_'
```

The test checks that `/infra/test` leaves the database empty, then applies BYO
and verifies that an active source blocks switching. It follows a signed-in
project's API-key webhook through its physical Kafka record, tenant Postgres
processing and delivery rows, and the incident mock. It checks that the platform
database has no pipeline rows for that project, then pauses and switches back.
The tenant database remains claimed and the project-specific topics remain.
Use a new database name on the next run; no test drops databases or topics.
