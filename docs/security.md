# Security

## Threat model (summary)

- Trusted admin for self-hosted deployment
- Public webhook surface on ingest at `/webhooks/{projectID}/{suffix}`
- Outbound HTTP abuse / SSRF via poll URLs, actions, proxy tests
- Duplicate side effects under at-least-once delivery
- Sensitive raw payloads retained in Kafka tiers

## Controls in V1 baseline

- No default password; bootstrap via `BOOTSTRAP_ADMIN_PASSWORD`
- bcrypt password hashes; HttpOnly session cookies
- Credentials encrypted with AES-GCM; plaintext never returned after create
- Direct transports set `Proxy: nil` (ignore process proxy env)
- Reject credentials-in-URL, metadata hosts; private IP blocking unless `DEV_MODE`
- Audit log for publish/pause/test/credential/proxy/retry
- UI treats payload JSON as text (no HTML injection of raw bodies)

## Hardening checklist

- [ ] Terminate TLS at reverse proxy; set `COOKIE_SECURE=true`
- [ ] Restrict `/metrics` at the network layer
- [ ] Do not publish broker/DB ports
- [ ] Rotate `ENCRYPTION_KEY` / `SESSION_SECRET` with documented procedure
- [ ] Set `DEV_MODE=false` and enforce egress ACLs on all processes, including the server's connection tests
- [ ] Require trusted TLS endpoints for both BYO stores; protect the shared encryption key separately from database backups
- [ ] Restrict the BYO role to its dedicated database and provision Kafka permissions for the effective project prefix. See [ADR 0003](adr/0003-tenant-infrastructure.md).
