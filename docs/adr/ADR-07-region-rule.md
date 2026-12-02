# ADR-07: Credential-scope region must equal `DD_S3_REGION`

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 2

## Context

`docs/s3-pivot.md` §8.3 contradicts itself: it says any region is accepted but
also that the scope must match the configured region. SDKs send a region in the
credential scope, and a mismatch causes confusing signature failures.

## Decision

The region in the credential scope must equal `DD_S3_REGION` (default
`us-east-1`). Any other value returns `AuthorizationHeaderMalformed`. The
service is always `s3`.

## Consequences

- One unambiguous rule.
- Clients must configure the region to match the server, which is normal S3
  behavior and is documented in the client examples.
