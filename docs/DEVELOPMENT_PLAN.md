# distributed-drive → S3-Compatible Object Store: End-to-End Development Plan

Status: Draft v1 (2026-12-02)
Owner: Sovichea
Companion documents: `architecture.md` (current layering), `s3-pivot.md` (target design)

This plan turns the pivot design into an ordered, gated build from clean baseline to a released v0.1. It incorporates the corrections from the design review: encrypted (not hashed) secrets, aws-chunked upload decoding, segment-based multipart, final-stripe shrinking, route isolation, and device-distinct erasure coding.

---

## 0. How to use this plan

- Every phase ends in a **gate**: a concrete, automatable check. A phase is not done until its gate passes and it is committed on its own.
- Estimates are solo-developer, focused time, in weeks. They are planning figures, not commitments. Re-estimate after Phase 4.
- Decisions in §1 are locked before Phase 0 closes. Changing one later means revisiting the phases that depend on it, which is called out in each case.

---

## 1. Architecture decision records (lock before Phase 0 closes)

| ID | Decision | Rationale | Affects |
| --- | --- | --- | --- |
| ADR-01 | **Secrets are stored encrypted, not hashed.** AES-256-GCM with a key derived from `DD_S3_ACCESS_KEY_MASTER`. Decrypted per verification, cached in memory for the process lifetime. | SigV4 derives its signing key from the raw secret, so a one-way hash cannot verify signatures. Supersedes `s3-pivot.md` §8.1 and §14. | Phase 1, 2 |
| ADR-02 | **Multipart parts are independently encoded segments.** An object is an ordered list of segments. Completion writes metadata only and never re-encodes bytes. | Parts arrive out of order and in parallel, so a single byte stream cannot be built. Supersedes the assemble-then-reshard approach in Phase 6 of the pivot doc. | Phase 7 |
| ADR-03 | **The final stripe of an object uses shard size `ceil(tail / K)`**, rounded to a block boundary. Interior stripes keep the full chunk size. | Removes most padding for small and tail-heavy objects. Each shard row stores its own length, so uniform shard sizes aren't required. | Phase 4a |
| ADR-04 | **Default chunk size is 1 MiB** (`MaxChunkSize` unchanged). The 8 MiB default in the pivot doc's Appendix A is reverted. | 8 MiB pads a 3 MiB file to 48 MiB under K=4, M=2. | Phase 9 |
| ADR-05 | **S3 is served on its own listener** (`DD_S3_ADDR`). The `/api` and `/health` routes stay on the admin listener. | Path-style addressing makes `GET /{bucket}` collide with `/api` and `/health`. Separate listeners also let operators firewall S3 and admin independently. | Phase 3 |
| ADR-06 | **Erasure coding requires distinct devices.** Startup refuses an EC layout unless every configured root sits on a different `st_dev`, unless the operator sets `DD_ALLOW_SHARED_DEVICE=true` explicitly. Default layout is single-root, no parity. | EC across directories on one disk gives overhead with no protection. | Phase 9 |
| ADR-07 | **Region rule:** the region in the credential scope must equal `DD_S3_REGION` (default `us-east-1`). Any other value returns `AuthorizationHeaderMalformed`. | Resolves the contradiction in pivot §8.3. | Phase 2 |
| ADR-08 | **Path-style addressing only.** Virtual-hosted style is a non-goal for V1. | Avoids wildcard DNS and TLS. Documented as `addressing_style=path` for boto3. | Phase 3, 11 |
| ADR-09 | **Google Drive and Google sign-in are frozen out of the default build.** The packages stay in the tree behind a build tag `gdrive`. They are not deleted in V1. | Keeps the diff reviewable and preserves the option. | Phase 0, 12 |
| ADR-10 | **Upload integrity:** the object row is written before the body is read. The body's SHA-256 is checked against the signed `x-amz-content-sha256` (or the trailer checksum) at end-of-stream. On mismatch, the upload is aborted and its shards deleted. | Gives the no-spool path a defined failure mechanism. | Phase 4 |
| ADR-11 | **Versioning, ACLs, lifecycle, and bucket policies are out of V1.** | Scope control. The schema leaves room (`version_id` column) without implementing it. | All |

Each ADR gets a short file under `docs/adr/` in Phase 0.

---

## 2. Scope, assumptions, and team

- **Team:** one developer, part-time or focused, plus review by one other engineer at each gate if available.
- **Target platforms:** `linux/amd64` and `linux/arm64`. macOS for development.
- **Language and toolchain:** Go 1.26.x, `CGO_ENABLED=0`.
- **Runtime budget:** idle RSS under 100 MiB, under 400 MiB at modest load.
- **Client compatibility floor:** `aws-cli` v2, `boto3` (current release), `rclone` (current release), `restic` (current release). Any other client is best effort.

---

## 3. Phase plan

Phase numbers are renumbered from the pivot doc to reflect ADR-03 and ADR-02: the storage-engine changes now come before object operations.

### Phase 0 — Baseline, decisions, and repo hygiene (≈0.5 wk)

**Work**
- Commit or stash the pending auth, provisioning, and tenant-scoping diff (≈2,780 insertions). If it isn't ready, stash it on a named branch.
- Write `docs/adr/` with ADR-01 to ADR-11.
- Add the `gdrive` build tag per ADR-09; confirm `go build ./...` and `go build -tags gdrive ./...` both pass.
- Add CI (GitHub Actions or equivalent): `make check` (build, vet, `gofmt -l -s`, staticcheck) and `make test-race`, on `linux/amd64` and `linux/arm64`.

**Gate:** `git status` clean on `main`. CI green on both architectures. ADRs merged.

---

### Phase 1 — Schema and metadata model (≈1 wk)

**Work**
- Migration `0006_object_store.sql` (from pivot §9.1), with these corrections:
  - `credentials.secret_enc BLOB NOT NULL` and `secret_nonce BLOB NOT NULL`, replacing `secret_hash` (ADR-01).
  - `multipart_uploads` gains `chunk_size INTEGER NOT NULL` so the object's layout is fixed at creation (ADR-02, ADR-04).
  - `multipart_parts` gains `sha256 TEXT NOT NULL` and `md5 TEXT NOT NULL`.
  - Add `segments` (or reuse `files` with a `segment_index` column) so an object is an ordered list of segments (ADR-02).
  - Add `files.shard_len_tail INTEGER` for ADR-03.
- Migration `0007`: the `chunks` table gets a `shard_len` column. Existing rows default to the chunk size.
- Extend `internal/metadata` with `Account`, `Credential`, `MultipartUpload`, `MultipartPart`, `Segment`.
- SQLite implementations with tests against a real database, one file per aggregate.

**Gate:** `go test ./internal/metadata/... ./internal/db/migrate/...` green. A migration test applies 0001–0007 to an empty database and to a database containing 0005 rows, and both succeed.

---

### Phase 2 — Credentials and SigV4 header verification (≈1.5 wk)

**Work**
- `internal/sigv4` (pure, no HTTP dependency):
  - Canonical request, string-to-sign, signing-key derivation.
  - Header-form verification: parse `Authorization`, enforce `host` in SignedHeaders, skew ≤ 5 minutes, constant-time compare.
  - Region rule per ADR-07.
- Known-answer tests from the AWS SigV4 test suite (`get-vanilla`, `post-header-key-sort`, `get-unreserved`, and others), plus fuzzing for the `Authorization` parser.
- `internal/auth/credentials`:
  - Key generation (`DD0` prefix plus 16 random bytes, base32).
  - Secret generation (40 random bytes, base64url).
  - AEAD encryption at rest per ADR-01, with the nonce stored alongside.
  - Revocation: `revoked_at` set means every request is refused with `InvalidAccessKeyId`.
- `dd adm create-key` and `dd adm revoke-key` (subset of Phase 10, pulled forward for testing).

**Gate:** Known-answer vectors pass. A fuzz run of 10 minutes produces no panics. A test signed with a real `aws-cli` (run against a unit-test HTTP handler that calls `sigv4.Verify`) is accepted; a tampered one returns `SignatureDoesNotMatch`.

---

### Phase 3 — S3 listener, bucket operations, errors (≈1 wk)

**Work**
- `internal/s3api` with a separate listener per ADR-05. Mount `/health` on the admin listener only.
- Path-style routing: `/`, `/{bucket}`, `/{bucket}/{key...}`.
- Bucket operations: `ListBuckets`, `CreateBucket`, `DeleteBucket` (empty only, `BucketNotEmpty` otherwise), `HeadBucket`.
- Bucket name validation (S3 DNS-style rules for path-style too, to keep clients happy).
- XML responses and error envelope (pivot §10.4). Request IDs from the existing middleware.
- `internal/object` bucket service: the existing pool rules, renamed at the service boundary only.

**Gate:** `aws --endpoint-url http://127.0.0.1:9000 s3api create-bucket / list-buckets / head-bucket / delete-bucket` all succeed. `boto3` create, list, and delete succeed. `DeleteBucket` on a non-empty bucket returns `409 BucketNotEmpty`. Admin `/api` still answers on its own port.

---

### Phase 4a — Storage engine changes (≈1 wk)

Done before Phase 4 because object operations depend on these.

**Work**
- ADR-03: final-stripe shard sizing. Update `chunker.Plan` so the last stripe's shard length is `ceil(tail/K)` rounded up to a block boundary, and record it. Property test: for all sizes and K in a sweep, split and join are identical, and the padded total is ≤ `size + K*blockSize + parity overhead`.
- Key length: raise the object-key limit to 1024 UTF-8 bytes via a separate constant. Keys are opaque bytes; no `/` interpretation in the engine. The admin API keeps its 128-byte limit.
- `store.DeleteFile`: deletes metadata, then shards, idempotently. Retries are safe. Interrupted deletes are reclaimed by the sweep.
- Size-unknown upload path: `Upload` accepts an `io.Reader` with no size. The total is accumulated as the stream is consumed.
- Small-object inlining (open decision D-2, default: **implement at threshold 64 KiB**): objects below the threshold are stored as a single replicated blob in SQLite. This avoids per-object shard files.

**Gate:** `go test ./internal/chunker/... ./internal/store/...` green, including the new property tests. A benchmark records padded bytes per object for sizes 1 KiB, 10 KiB, 1 MiB, 3 MiB, and 100 MiB, with the result written to `docs/bench/padding.md`.

---

### Phase 4 — Object PUT, GET, HEAD, DELETE, LIST (≈2 wk)

**Work**
- `PutObject`:
  - Streaming body into `store.Upload`.
  - Decoding of `Content-Encoding: aws-chunked` for `STREAMING-AWS4-HMAC-SHA256-PAYLOAD` (per-chunk signature chain seeded by the header signature) and `STREAMING-UNSIGNED-PAYLOAD-TRAILER` (trailer checksum verified).
  - `x-amz-content-sha256` handling: a hex hash is verified at end-of-stream (ADR-10); `UNSIGNED-PAYLOAD` is accepted only over TLS or on loopback, controlled by config.
  - MD5 and SHA-256 computed in one pass. ETag is the hex MD5, quoted.
  - On mismatch: abort, delete shards, return `BadDigest` or `XAmzContentSHA256Mismatch`.
- `GetObject` and `HeadObject` via `store.Download`. `Content-Type`, `Content-Length`, `Last-Modified`, `ETag`.
- `DeleteObject` returns `204` whether or not the key existed (S3 semantics).
- `ListObjectsV2`: prefix, delimiter, `max-keys`, `continuation-token` (opaque, encodes last key), `CommonPrefixes`, `KeyCount`, `IsTruncated`.
- Object key validation, including rejection of keys longer than 1024 bytes with `KeyTooLongError`.

**Gate:**
- `aws s3 cp`, `aws s3 ls`, and `boto3.put_object` / `get_object` round-trip with matching SHA-256 for sizes 0 B, 1 B, 1 KiB, 1 MiB, 100 MiB.
- `boto3` with default settings (current release, which sends aws-chunked trailers) succeeds with no configuration beyond endpoint and path style.
- A corrupted body (flipped byte delivered by a test proxy) is rejected, and no object row remains in `committed`.

---

### Phase 5 — HTTP semantics and compatibility hardening (≈1 wk)

**Work**
- `Range: bytes=start-end` and suffix ranges → `206`, `Content-Range`, `Accept-Ranges`. Unsatisfiable ranges → `416 InvalidRange`.
- Conditionals: `If-Match`, `If-None-Match` (including `*`), `If-Modified-Since`, `If-Unmodified-Since`.
- `Content-MD5` verification on PUT.
- CORS: `OPTIONS` preflight; configurable `DD_S3_CORS_ALLOW_ORIGIN`; exposed headers include `ETag`, `x-amz-request-id`.
- `x-amz-request-id` and `x-amz-id-2` on every response.
- Every error path returns the S3 XML envelope. A test asserts no plain-text error leaks from the S3 listener.

**Gate:** `rclone copy` up and down, plus `rclone check`, succeed. A browser `fetch` with CORS succeeds from another origin. Range requests match a reference slice for 20 random ranges over a 10 MiB object.

---

### Phase 6 — Multipart upload (≈1.5 wk)

**Work**
- Operations: `CreateMultipartUpload`, `UploadPart`, `CompleteMultipartUpload`, `AbortMultipartUpload`, `ListParts`, `ListMultipartUploads`.
- Per ADR-02:
  - Each part is encoded as its own segment with the upload's `chunk_size`.
  - `UploadPart` returns the part's MD5-based ETag; part SHA-256 is recorded.
  - Re-uploading the same part number replaces the previous segment and deletes its shards.
- `CompleteMultipartUpload`:
  - Validates the client's part list (ascending, ETags match, all parts except the last ≥ 5 MiB).
  - Writes the segment list and the object's composite ETag (`md5-of-md5s-N`) in one transaction.
  - No bytes are re-read or re-encoded.
- Abandoned uploads: the sweep removes uploads older than `DD_S3_MULTIPART_TTL` (default 7 days) and their segments.
- `ListParts` and `ListMultipartUploads` support pagination (`part-number-marker`, `max-parts`, `key-marker`, `upload-id-marker`).

**Gate:** `aws s3 cp` of a 1 GiB file with `multipart_threshold=8MB` succeeds and the SHA-256 matches. `rclone` large-file upload succeeds. An aborted upload leaves no shards (verified by counting files under each root). A sweep test removes an expired upload.

---

### Phase 7 — Presigned URLs (≈0.5–1 wk)

**Work**
- Query-string SigV4 in `sigv4` and `s3api/auth.go`.
- `X-Amz-Expires` ≤ 604800 (7 days), enforced.
- Presigned GET and PUT. PUT over presigned URLs uses the same integrity rules as Phase 4 (ADR-10). Unsigned payload is accepted for presigned PUT only when the signature includes `UNSIGNED-PAYLOAD`.
- Signature-over-query-string canonicalization, with the `X-Amz-Signature` parameter excluded.

**Gate:** `boto3.generate_presigned_url` GET and PUT work with `curl`. A request after expiry returns `403 AccessDenied` with the `Expired` message. A request with a modified query parameter returns `SignatureDoesNotMatch`.

---

### Phase 8 — Multi-drive erasure coding and repair (≈1 wk)

**Work**
- Configure multiple roots through `DD_STORAGE_LOCAL_ROOTS`; enforce ADR-06 at startup.
- Per-bucket layout (K, M, chunk size, encrypted) stored on the bucket row; default from config.
- Placement verification: after an upload, a test asserts shards are spread across at least K+M distinct roots.
- Failure simulation command (`dd dev drop-root <name>`) that renames a root's directory aside, for tests only, behind `DD_DEV_MODE=true`.
- Repair and scrub exercised against a dropped root.

**Gate:** Upload with K=4, M=2 across six roots. Drop two roots. Download returns the correct SHA-256. Run repair against replacement roots. Scrub reports zero corrupt shards. Startup refuses a same-device layout unless `DD_ALLOW_SHARED_DEVICE=true`.

---

### Phase 9 — Admin CLI and configuration (≈0.5 wk)

**Work**
- `dd adm create-account`, `create-key`, `revoke-key`, `list-buckets`, `create-bucket`, `delete-bucket`, `repair`, `scrub`, `sweep`.
- Config (corrected from pivot Appendix A):
  ```text
  DD_S3_ADDR=:9000
  DD_ADMIN_ADDR=:8080
  DD_S3_REGION=us-east-1
  DD_S3_ACCESS_KEY_MASTER=            # required; 32+ bytes; no default
  DD_S3_CORS_ALLOW_ORIGIN=
  DD_S3_MULTIPART_TTL=168h
  DD_STORAGE_LOCAL_ROOTS=./data/drive-a
  DD_ALLOW_SHARED_DEVICE=false
  DD_BUCKET_DEFAULT_DATA_CHUNKS=4
  DD_BUCKET_DEFAULT_PARITY_CHUNKS=2
  DD_BUCKET_DEFAULT_CHUNK_SIZE=1048576   # ADR-04
  DD_BUCKET_DEFAULT_ENCRYPTED=true
  DD_DATABASE_PATH=./data/distributed-drive.db
  DD_LOG_LEVEL=info
  ```
- Startup validation: master key present and long enough, roots exist and are writable, EC layout feasible for root count, and the region is well-formed. Each failure is a distinct, readable error.
- `.env.example`, `docs/configuration.md`, and `README.md` updated.

**Gate:** A fresh machine can follow the README alone to create an account, key, and bucket, and then upload and download a file with the AWS CLI.

---

### Phase 10 — Compatibility and end-to-end test suite (≈1 wk)

**Work**
- `scripts/s3-compat.sh` runs the matrix below against a live server using `aws-cli`, `boto3`, `rclone`, and `restic`.
- Go integration tests use the AWS SDK for Go v2 as a second, independent client.
- Tenancy tests: account A cannot read or list account B's bucket; responses are `404`, never `403`.

**Compatibility matrix**

| Scenario | Clients | Expected |
| --- | --- | --- |
| Round-trip, 0 B to 1 GiB | aws-cli, boto3, rclone, Go SDK | SHA-256 identical |
| Multipart 1 GiB | aws-cli, rclone | Correct bytes and composite ETag |
| Range (20 random) | boto3, Go SDK | Correct slices |
| Conditionals | boto3, Go SDK | Correct 304 and 412 |
| List pagination (10k keys) | aws-cli, boto3 | Complete, ordered, no duplicates |
| Presigned GET and PUT | boto3, curl | Works, then expires |
| Degraded read (M roots removed) | all | Correct bytes |
| Over-failure (M+1 removed) | all | 503, never corrupt bytes |
| restic init, backup, restore | restic | Restore matches source |
| Tenancy | all | 404, no leak |

**Gate:** `make test-race` green. `scripts/s3-compat.sh` green on a clean container. Results committed to `docs/compat/`.

---

### Phase 11 — Hardening (≈1.5 wk)

**Work**
- **Security review** against the threat model in §5. Focus areas: signature verification, XML parsing (XXE is not possible with Go's decoder, but XML bombs need limits), path handling in the local provider, and the master-key lifecycle.
- **Limits:** maximum object size, maximum keys per list, request header size, XML body size (1 MiB), concurrent upload cap per account.
- **Fuzzing:** the `Authorization` parser, XML request bodies, query-string parsing, and the aws-chunked decoder.
- **Crash consistency:** kill the process mid-upload, mid-multipart-complete, and mid-delete (tests use a fault-injection writer). After restart, the sweep and repair leave no orphan shards and no committed row without its shards.
- **Load test:** 50 concurrent clients doing mixed PUT and GET for 30 minutes. Record p50, p99, RSS, and open file count. Targets in §4.
- **Backup and restore:** documented procedure for the SQLite file plus roots, with a restore test. Use SQLite's online backup API, not a file copy, while the server is running.
- **Observability:** structured logs with request ID and account ID; Prometheus metrics at `/metrics` on the admin listener (requests, latency, bytes, shard repair counts).

**Gate:** Security findings triaged, with no open high-severity items. Fuzzers run clean for 30 minutes each. Crash tests pass. Load-test targets met or the deviation is documented and accepted.

---

### Phase 12 — Packaging, documentation, and release (≈1 wk)

**Work**
- Dockerfile: multi-stage, distroless or scratch base, non-root user, one volume, `CGO_ENABLED=0`, both architectures via buildx.
- `docker-compose.yml` for S3 mode: one service, one volume, healthcheck on the admin listener.
- Release automation: tagged builds publish binaries (checksums and SBOM) and the image.
- Documentation:
  - `README.md` rewritten as an object-store README.
  - `docs/architecture.md` updated: S3 layer, auth layer, object layer, and the unchanged engine.
  - `docs/operations.md`: backup, restore, adding a root, repair, key rotation.
  - `docs/limitations.md`: honest V1 scope and what is deferred.
- Release notes for v0.1.0.

**Gate:** `docker compose up` on a fresh machine, then the README's AWS CLI workflow, succeeds. Release artifacts verify against their checksums.

---

## 4. Targets

| Metric | Target | Measured in |
| --- | --- | --- |
| Idle RSS | < 100 MiB | Phase 11 |
| RSS under load (50 clients) | < 400 MiB | Phase 11 |
| PUT 1 MiB p99 (local disk, 4 roots) | < 150 ms | Phase 11 |
| GET 1 MiB p99 | < 100 ms | Phase 11 |
| Padding overhead, 10 KiB objects | ≤ 2× logical size after inlining | Phase 4a |
| Padding overhead, 100 MiB objects | ≤ 1.25× logical size at K=4, M=2 (parity overhead alone is 1.5×, so this target is on-disk total per logical byte relative to the parity-free baseline; restate in Phase 4a benchmark) | Phase 4a |
| Startup time | < 1 s with 10k objects | Phase 11 |

The padding targets are restated against measured numbers in Phase 4a. The parity overhead alone at K=4, M=2 is 1.5×, so the target is about padding, not total cost.

---

## 5. Threat model (summary)

| Asset | Threat | Control |
| --- | --- | --- |
| Account secrets | Database leak | Encrypted at rest (ADR-01); master key separate from DB |
| Master key | Config leak | Operator-supplied, never logged, never defaulted |
| Object bytes | Node read | Server-side encryption before shard placement |
| Object bytes | Node tamper | Per-shard and per-object SHA-256 checks; scrub |
| Tenancy | Cross-account access | Ownership checked in SQL; 404 on mismatch |
| Availability | Upload exhaustion | Body and concurrency limits (Phase 11) |
| Availability | Abandoned uploads | Multipart TTL and sweep |
| Integrity | Truncated or altered upload | ADR-10 end-of-stream verification |
| Replay | Signed request reused | Skew window; presigned expiry; no nonce store in V1 (documented limitation) |

---

## 6. Testing strategy

| Layer | Tooling | Runs in |
| --- | --- | --- |
| Unit | `go test`, table tests | Every commit |
| Property | `testing/quick` or `rapid` for chunker and layout | Every commit |
| Fuzz | Go native fuzzing | Nightly, 10 min per target |
| Integration (real SQLite, real localfs, real HTTP) | `go test -tags integration` | Every PR |
| Compatibility | `scripts/s3-compat.sh` in a container | Every PR touching `s3api` or `object` |
| Crash | Fault-injection writer | Every PR touching `store` or `object` |
| Load | `k6` or a Go harness | Phase gates and release candidates |
| Race | `make test-race` | Every PR |

**CI tiers**
- PR: build, vet, unit, property, integration, race, compat (smoke subset).
- Nightly: full compat, fuzz, crash.
- Release candidate: everything, plus load and the Docker build.

---

## 7. Risks and mitigations

| # | Risk | Likelihood | Impact | Mitigation | Owner phase |
| --- | --- | --- | --- | --- | --- |
| R-1 | SDK behavior differs from documented SigV4 (chunk signing, trailers) | High | High | Build compat tests early (Phase 4); capture real client traffic as fixtures | 2, 4 |
| R-2 | Padding makes small-object workloads uneconomic | Medium | High | ADR-03 and inlining (Phase 4a); benchmark before Phase 5 | 4a |
| R-3 | Multipart completion cost grows with object size | Medium | Medium | ADR-02 segments; no re-encode | 6 |
| R-4 | Single-disk deployments believe they have redundancy | High | High | ADR-06 device check; docs; default single-root | 8, 9 |
| R-5 | Master-key loss makes all secrets unrecoverable | Medium | High | Key rotation procedure; backup guidance; explicit startup warning on first use | 9, 12 |
| R-6 | SQLite write contention under concurrent PUTs | Medium | Medium | WAL mode; one writer connection; measure in load test | 11 |
| R-7 | Scope creep toward IAM, versioning, or clustering | High | Medium | ADR-11; non-goals reviewed at each gate | All |
| R-8 | Solo bus factor and review gaps | Medium | Medium | Written ADRs; per-phase commits; second reviewer at gates if available | All |
| R-9 | `modernc.org/sqlite` performance at load | Low | Medium | Benchmarked in Phase 11; migration path to `mattn/go-sqlite3` documented if CGO is later acceptable | 11 |
| R-10 | Client default changes break compatibility | Medium | High | Compat suite runs on current client releases monthly | 10, ongoing |

---

## 8. Milestones and go/no-go

| Milestone | Phases | Cumulative (solo weeks, rough) | Go/no-go question |
| --- | --- | --- | --- |
| M1 — Auth and buckets | 0–3 | ≈4 | Does `boto3` authenticate and manage buckets? If not, stop and redesign auth. |
| M2 — Storage engine ready | 4a | ≈5 | Is padding acceptable for small objects? If not, adjust inlining threshold before Phase 4. |
| M3 — Core S3 | 4–5 | ≈9 | Do the SDK round-trips and `rclone` pass unmodified? |
| M4 — Full V1 surface | 6–7 | ≈11 | Do multipart and presigned work with real clients? |
| M5 — Redundancy | 8–9 | ≈13 | Does degraded read and repair work on six roots? |
| M6 — Release candidate | 10–12 | ≈16 | Are all compat, crash, and load gates green? |

Re-estimate after M3. If the actual rate is more than 30% over plan, cut scope from the Post-V1 backlog to protect M6 rather than extending the schedule.

---

## 9. Open decisions

| ID | Question | Default if undecided | Needed by |
| --- | --- | --- | --- |
| D-1 | Keep Google Drive as a supported provider in V1, or fully frozen? | Frozen behind build tag (ADR-09) | Phase 0 |
| D-2 | Small-object inlining threshold | 64 KiB | Phase 4a |
| D-3 | Accept `UNSIGNED-PAYLOAD` over plain HTTP on non-loopback addresses? | No (TLS or loopback only) | Phase 4 |
| D-4 | Multipart part size floor enforced server-side beyond S3's 5 MiB? | Match S3 (5 MiB) | Phase 6 |
| D-5 | Ship a `mattn`-free static binary only, or also a CGO build for performance? | Static only | Phase 12 |
| D-6 | Public name and license | Decide before Phase 12 | Phase 12 |

---

## 10. Post-V1 backlog (not scheduled)

- Object versioning (`ListObjectVersions`, delete markers).
- Per-bucket and per-key IAM policies, with a minimal policy evaluator.
- Virtual-hosted-style addressing.
- Bucket lifecycle (expiration by prefix and age).
- `CopyObject` (metadata-only where the same layout applies).
- Server-side encryption with customer-provided keys (SSE-C).
- Replication to a second instance.
- Presigned POST (browser form uploads).
- Object tagging.
- Web admin UI.
- Raft or another consensus layer, only if multi-node becomes a goal. Not planned.

---

## 11. Working agreements

- **Branches:** one branch per phase, named `phase-NN-slug`. Squash-merge into `main` after the gate passes.
- **Commits:** one logical change per commit; the message names the mechanism, not the activity.
- **Definition of done for any task:** code, tests at the right tier, docs updated where behavior changes, `make check` and `make test-race` green, and the phase gate's check recorded in the PR description.
- **ADR rule:** any change that reverses a decision in §1 requires a new ADR before code changes.
- **Review rule:** each gate's evidence (command output, compat results, benchmark numbers) is attached to the PR, not summarized.

---

## 12. Immediate next actions (this week)

1. Phase 0: clean the tree, write ADR files, add CI.
2. Confirm D-1 and D-2 (both have safe defaults, so these can proceed without waiting).
3. Start Phase 1: write migration `0006` with the ADR-01 and ADR-02 corrections, and get the migration test green before any Go code.
4. Prototype aws-chunked decoding in a standalone file against a captured `boto3` request, before Phase 4. This is the highest-risk unknown (R-1), and it's cheap to test in isolation.

---

## Appendix A — Changes from `s3-pivot.md`

| Pivot doc location | Change in this plan | Reason |
| --- | --- | --- |
| §8.1, §14 secret hashing | Encrypted at rest (ADR-01) | SigV4 needs the raw secret |
| §8.3 region rule | Single rule (ADR-07) | Internal contradiction |
| §9.1 `multipart_*` | Adds chunk size, part hashes, segments | ADR-02, ADR-04 |
| §10.2 integrity | Defined failure mechanism (ADR-10) | No-spool needs one |
| Phase 2 gate | Moved to Phase 3 (needs HTTP) | Gate was unrunnable |
| Phase 3 mount at `/` | Separate listener (ADR-05) | Route collision |
| Phase 4 | Engine changes split into Phase 4a | Dependency order |
| Phase 6 assemble-and-reshard | Segments (ADR-02) | Avoids double write |
| Appendix A chunk size 8 MiB | 1 MiB (ADR-04) | Padding |
| Phase 8 multi-root EC | Device check (ADR-06) | Redundancy must be real |
| `aws-chunked` as a risk | Required work in Phase 4 | Breaks default SDK uploads |
