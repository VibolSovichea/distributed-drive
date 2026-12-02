# ADR-11: Versioning, ACLs, lifecycle, and bucket policies are out of V1

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** All phases

## Context

The surface of S3 is large. Implementing versioning, IAM-style policies, ACLs,
and lifecycle in V1 multiplies scope and risk without serving the core goal of
a lightweight, single-binary object store.

## Decision

The following are out of V1:

- Object versioning and delete markers (the schema keeps a `version_id` column
  for later, without implementing it).
- ACLs and bucket policies.
- Lifecycle rules.
- IAM users/groups/roles and STS.

Requests for deferred operations return `501 NotImplemented`.

## Consequences

- Scope stays controlled and reviewable.
- The schema leaves room to add versioning later.
- The limitations are documented honestly in `docs/limitations.md`.
