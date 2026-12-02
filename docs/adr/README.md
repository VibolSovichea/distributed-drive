# Architecture Decision Records

This directory records the decisions that shape the S3-compatible object store
pivot. An ADR is locked when the phase that depends on it closes. Reversing one
requires a new ADR before any code changes.

| ID | Decision | Status | Phase |
| --- | --- | --- | --- |
| [ADR-01](ADR-01-secrets-encrypted-at-rest.md) | Secrets are stored encrypted, not hashed | Accepted | 1, 2 |
| [ADR-02](ADR-02-multipart-segments.md) | Multipart parts are independently encoded segments | Accepted | 7 |
| [ADR-03](ADR-03-final-stripe-sizing.md) | Final stripe uses `ceil(tail/K)` shard size | Accepted | 4a |
| [ADR-04](ADR-04-default-chunk-size.md) | Default chunk size is 1 MiB | Accepted | 9 |
| [ADR-05](ADR-05-separate-s3-listener.md) | S3 is served on its own listener | Accepted | 3 |
| [ADR-06](ADR-06-distinct-devices.md) | Erasure coding requires distinct devices | Accepted | 9 |
| [ADR-07](ADR-07-region-rule.md) | Credential-scope region must equal `DD_S3_REGION` | Accepted | 2 |
| [ADR-08](ADR-08-path-style-only.md) | Path-style addressing only | Accepted | 3, 11 |
| [ADR-09](ADR-09-gdrive-build-tag.md) | Google Drive is frozen behind a build tag | Accepted | 0, 12 |
| [ADR-10](ADR-10-upload-integrity.md) | Upload integrity is verified at end-of-stream | Accepted | 4 |
| [ADR-11](ADR-11-v1-exclusions.md) | Versioning, ACLs, lifecycle, policies are out of V1 | Accepted | All |

## Phase numbering note

The plan (`docs/DEVELOPMENT_PLAN.md`) numbers the first object-store migration
as `0006`, assuming migrations `0004` and `0005` (tenant scoping) already exist.
In this repository only `0001`–`0003` are present, so the object-store
migrations are renumbered to `0004_object_store.sql` and `0005_chunk_shard_len.sql`.
The ADR content is unchanged; only the file names differ.
