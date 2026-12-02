# ADR-03: Final stripe uses `ceil(tail/K)` shard size

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 4a

## Context

With a uniform shard size equal to the chunk size, the final stripe of a file
is zero-padded up to `K * chunk_size`. This is wasteful for tail-heavy and small
objects.

## Decision

The final stripe's shard length is `ceil(tail / K)`, rounded up to a block
boundary. Interior stripes keep the full chunk size. Each shard row stores its
own length (`chunks.shard_len`, `files.shard_len_tail`), so uniform shard sizes
are not required.

## Consequences

- Small and tail-heavy objects use much less disk.
- The reader must use per-shard lengths rather than assuming a uniform size.
- Property tests must prove split/join identity across sizes and K values, and
  that padded total is `≤ size + K*blockSize + parity overhead`.
