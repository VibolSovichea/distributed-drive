# ADR-06: Erasure coding requires distinct devices

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 9 (and Phase 8)

## Context

Erasure coding across directories that live on one physical disk gives all the
storage overhead of parity with none of the protection: losing that disk loses
every shard.

## Decision

At startup, refuse an erasure-coded layout unless every configured root resolves
to a different `st_dev`, unless the operator explicitly sets
`DD_ALLOW_SHARED_DEVICE=true`. The default layout is a single root with no
parity.

## Consequences

- Redundancy claims are honest by default.
- Development on one disk requires the explicit override.
- The device check runs during startup validation with a readable error.
