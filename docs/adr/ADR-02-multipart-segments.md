# ADR-02: Multipart parts are independently encoded segments

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 7 (multipart)

## Context

Multipart parts arrive out of order and in parallel, so a single byte stream
cannot be assembled incrementally without buffering the whole object. The pivot
document proposed assembling parts and re-sharding at completion, which writes
every byte twice.

## Decision

An object is an ordered list of **segments**. Each part is encoded as its own
segment using the upload's `chunk_size`, which is fixed at `CreateMultipartUpload`
time and recorded in `multipart_uploads.chunk_size`.

- `UploadPart` writes one segment and returns the part's MD5-based ETag, storing
  the part's SHA-256 and MD5.
- Re-uploading a part number replaces the previous segment and deletes its shards.
- `CompleteMultipartUpload` writes the ordered segment list and the composite
  ETag (`md5-of-md5s-N`) in one transaction. It never re-reads or re-encodes
  bytes.

## Consequences

- Completion cost is independent of object size.
- The object reader concatenates segments in order.
- A table (`segments`) or a `segment_index` column is required so the ordered
  list is explicit.

Supersedes the assemble-then-reshard approach in `s3-pivot.md` Phase 6.
