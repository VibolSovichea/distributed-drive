# ADR-04: Default chunk size is 1 MiB

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 9, Phase 4a

## Context

The pivot document's Appendix A proposed an 8 MiB default chunk size. Under
K=4, M=2 an 8 MiB chunk pads a 3 MiB file to 48 MiB. Padding dominates small
objects.

## Decision

Keep `MaxChunkSize` unchanged and set the default chunk size to **1 MiB**
(`DD_BUCKET_DEFAULT_CHUNK_SIZE=1048576`). Revert the 8 MiB default.

## Consequences

- Small objects waste far less space.
- Larger objects span more stripes, so more metadata rows; acceptable.
- Combined with ADR-03 and inlining, small-object overhead is bounded.
