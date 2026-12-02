# ADR-05: S3 is served on its own listener

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 3

## Context

Path-style addressing makes `GET /{bucket}` collide with existing admin routes
such as `/api` and `/health`. Sharing one listener would require fragile
precedence rules and would prevent independent firewalling.

## Decision

Serve the S3 API on its own listener at `DD_S3_ADDR`. The admin `/api` and
`/health` routes stay on the admin listener at `DD_ADMIN_ADDR`. `/health` is
mounted on the admin listener only.

## Consequences

- Clean route isolation: the S3 router owns `/`, `/{bucket}`, `/{bucket}/{key...}`.
- Operators can firewall S3 and admin independently.
- Healthchecks and metrics target the admin listener.
