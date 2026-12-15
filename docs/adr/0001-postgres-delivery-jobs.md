# ADR 0001: PostgreSQL durable delivery jobs

## Status

Accepted (per product specification section 23)

## Decision

Use tenant PostgreSQL tables `delivery_jobs` / `delivery_attempts` as the durable ledger for HTTP actions. Kafka carries raw and normalized events and outbound action commands. Commands reference jobs; they do not replace the authoritative job payload, status or retry schedule.

## Consequences

- State evaluation and job enqueue are atomic in one DB transaction.
- Avoids dual sources of truth between Kafka retry topics and DB state.
- Job throughput is bound by PostgreSQL; acceptable for V1, revisit if needed.
