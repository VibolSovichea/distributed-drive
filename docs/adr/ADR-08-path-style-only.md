# ADR-08: Path-style addressing only

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 3, Phase 12

## Context

Virtual-hosted-style addressing (`bucket.host/key`) requires wildcard DNS and
wildcard TLS certificates, which is a poor fit for a self-hosted single-binary
service.

## Decision

Support **path-style addressing only**: the bucket is the first path segment,
`http://host:port/my-bucket/my/key`. Virtual-hosted style is a V1 non-goal.

## Consequences

- No wildcard DNS or TLS.
- Client configuration uses `addressing_style=path` (boto3) or
  `force_path_style = true` (rclone).
- Documented in the README and client examples.
