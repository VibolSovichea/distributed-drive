# ADR-10: Upload integrity is verified at end-of-stream

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 4

## Context

The no-spool path streams the body straight into the storage engine. A body
that fails integrity checks must not leave a committed object behind.

## Decision

The object row is written before the body is read. While streaming, compute
MD5 (for the ETag) and SHA-256 in one pass. At end-of-stream, verify the body's
SHA-256 against the signed `x-amz-content-sha256` (or the trailer checksum).

On mismatch, abort the upload and delete its shards, then return `BadDigest` or
`XAmzContentSHA256Mismatch`. No row is left in `committed`.

## Consequences

- The no-spool path has a defined failure mechanism.
- A corrupted upload leaves no committed metadata and no orphan shards.
- `UNSIGNED-PAYLOAD` is accepted only over TLS or loopback (see open decision
  D-3), controlled by config.
