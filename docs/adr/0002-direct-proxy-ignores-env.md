# ADR 0002: Direct proxy mode ignores process proxy environment

## Status

Accepted

## Decision

When `proxy_ref` is `direct`, the shared HTTP transport sets `Proxy: nil` and never consults `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, or `NO_PROXY`.

## Rationale

Operators must be able to verify that an action truly bypasses a named proxy. Silent inheritance of environment proxies would make Scenario A acceptance unverifiable and create surprising egress paths.
