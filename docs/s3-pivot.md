# Pivot to a Lightweight S3-Compatible Object Store

> This document is the full engineering plan for changing `distributed-drive`
> from a Google-Drive-backed fault-tolerant file store into a lightweight,
> self-hosted, S3-compatible object storage service. It covers motivation,
> scope, current state, target architecture, the complete API surface, data
> model, authentication design, implementation phases, testing, and deployment.
> It is written to be executable: each phase has a concrete deliverable and a
> verification gate.

---

## 1. Executive summary

`distributed-drive` already contains a mature, tested storage engine: streaming
chunking, Reed-Solomon erasure coding, shard placement across storage nodes,
encrypted shards, integrity verification, repair, scrub, and abandonment
sweeping. All of it is written against provider-agnostic interfaces. The only
Google-specific parts are the Google Drive provider and Google sign-in.

The pivot is therefore **not a rewrite**. It is a change of front end and
identity model:

- Replace Google sign-in with **SigV4 access/secret keys**.
- Replace Google Drive as the primary storage backend with **local disks**.
- Replace the bespoke `/api/*` file routes with the **Amazon S3 REST API**.
- Reinterpret the existing *pool → file → chunk* model as *bucket → object →
  shard*.

The result is a single Go binary, backed by embedded SQLite and local storage,
that speaks enough S3 to work unmodified with the AWS CLI, `boto3`, `rclone`,
and similar tools, while keeping the existing erasure-coding engine available
as an optional redundancy layer across multiple attached drives.

**Feasibility: high.** The target stack (Go + `modernc.org/sqlite` + local
filesystem) is proven by several existing lightweight S3 implementations, and
this repository already owns the hardest part — the storage engine.

---

## 2. Motivation and problem statement

### 2.1 The status quo

Object storage today is split between two extremes:

- **Hyperscaler services** (AWS S3, GCS, Azure Blob): operationally excellent
  but create vendor lock-in, metered egress costs, and data-sovereignty
  concerns.
- **Self-hosted distributed systems** (Ceph, MinIO, SeaweedFS): powerful but
  heavy — multiple services, gigabytes of RAM, dedicated operators, and, in
  MinIO's case, a community edition that has moved to source-only maintenance.

There is a gap for the individual developer or small team who wants:

- A stable, standard API (S3) that does not require rewriting tooling.
- A single binary with no external database, no CGO, no JVM, no cluster.
- Resource usage that fits on a `$5` VPS or a Raspberry Pi.
- Backups that are just "copy the data directory".

### 2.2 Why this repository is the right starting point

The existing project already solves problems most lightweight S3 servers skip:

- **Erasure coding across independent failure domains** — today Google Drive
  accounts, tomorrow local disks or a mixture. This is genuinely rare in a
  single-binary service.
- **Streaming uploads/downloads with bounded memory** — no spooling to disk,
  no loading a whole object into RAM.
- **Per-shard and per-object SHA-256 verification** with repair and scrub.
- **Tenant scoping enforced in SQL**, so cross-account data leaks are
  structurally prevented.
- **A provider abstraction** (`StorageNode`) that is already generic.

These are exactly the pieces that are expensive to bolt on after the fact and
that make a "lightweight" service genuinely useful rather than a toy.

### 2.3 What we are deliberately giving up

- **Google Drive as a backend** is no longer the headline feature. It may be
  retained as an optional provider for hybrid setups, but it is no longer the
  default path.
- **Google sign-in** is replaced by key pairs. Browser-based login is a
  separate, later concern (see §14, Non-goals).
- **The bespoke REST API** is replaced by S3 semantics. It can stay mounted at
  `/api` for administrative use during the transition.

---

## 3. Goals and non-goals

### 3.1 Goals

1. **S3 API compatibility** sufficient for `aws s3`, `boto3`, `rclone`, and
   `restic` to work without modification.
2. **Single binary, single process**, no external services, no CGO.
3. **Embedded SQLite** for all metadata, using the existing pure-Go driver.
4. **Local filesystem storage** as the default backend, with optional
   erasure-coded redundancy across multiple configured directories.
5. **SigV4 authentication** for both header-signed requests and presigned URLs.
6. **Backward reuse** of the chunker, EC, placement, store, crypto, metadata,
   and localfs packages with minimal change.
7. **Incremental migration** — every phase leaves the tree buildable and
   testable.

### 3.2 Non-goals for V1

- Multi-node clustering, consensus (Raft/Paxos), or distributed metadata.
- PostgreSQL, Redis, Kafka, Kubernetes, or any external infrastructure.
- Full IAM: bucket policies, ACLs, users/groups/roles, STS assume-role.
- Object versioning, delete markers, lifecycle policies.
- Virtual-hosted-style addressing (`bucket.host/key`); path-style is enough.
- Browser sign-in, OAuth, or a web admin UI.
- `SelectObjectContent`, object lock, legal hold, tagging, torrent, Lambda.

These are deferred, not forbidden. The architecture keeps the SQL layer
isolated and the storage engine behind interfaces, so they can be added later
without a rewrite.

---

## 4. Current state

### 4.1 Technology

- Go 1.26.2, module `github.com/VibolSovichea/distributed-drive`.
- `github.com/go-chi/chi/v5` for HTTP routing.
- `modernc.org/sqlite` — embedded, pure-Go, no CGO.
- `github.com/klauspost/reedsolomon` for erasure coding.
- `github.com/oklog/ulid/v2` for monotonic identifiers.
- `golang.org/x/crypto` for AES-GCM / XChaCha20-Poly1305.

### 4.2 Packages and their fate

| Package | Role today | Pivot disposition |
| --- | --- | --- |
| `internal/chunker` | Fixed-size split + join with SHA-256 | **Unchanged** |
| `internal/ec` | Reed-Solomon codec wrapper | **Unchanged** |
| `internal/placement` | Shard → node assignment | **Unchanged** |
| `internal/store` | Upload/download/repair/scrub/sweep | **Minor changes** (see §7.3) |
| `internal/crypto` | Shard encryption | **Unchanged** |
| `internal/provider` | `StorageNode` abstraction | **Unchanged** |
| `internal/provider/localfs` | Local disk provider | **Unchanged** (becomes primary) |
| `internal/metadata` + `sqlite` | Domain model + SQL store | **Extended** (§9) |
| `internal/node` | Node registry + health checks | **Unchanged** |
| `internal/pool` | Pool rules + capacity | **Renamed concept → bucket** (§6) |
| `internal/provision` | Automatic pool creation | **Replaced** by bucket service |
| `internal/factory` | Google + localfs dispatch | **Simplified** (localfs primary) |
| `internal/gdrive` | Google Drive provider | **Retained as optional** |
| `internal/identity` | Google sign-in | **Removed** (replaced by SigV4) |
| `internal/auth` | Sessions + sign-in | **Replaced** by credential store |
| `internal/authflow` | Drive OAuth handshake | **Retained** only if gdrive stays |
| `internal/api` | Bespoke JSON REST API | **Coexists** during migration |
| `internal/fileapi` | `/api/pools/{id}/files` routes | **Coexists** during migration |
| `internal/app`, `config`, `db`, `id`, `logging` | Infrastructure | **Minor changes** |

### 4.3 Current schema

`users`, `sessions`, `pools`, `nodes`, `pool_nodes`, `files`, `chunks`,
`schema_migrations`. Migrations 0001–0005 are embedded and applied on startup.
Migration 0005 refuses to run against a database that already holds storage
rows, because tenant ownership cannot be inferred — this constraint remains in
force.

### 4.4 Health

`go build ./...`, `go vet ./...`, `gofmt -l -s .`, and `go test ./...` all pass
across 28 packages. There is a large uncommitted diff (≈2780 insertions) adding
sign-in, session, and tenant-scoping work. **Phase 0 of the pivot is to commit
that work or set it aside before adding new schema**, so the starting point is
clean.

---

## 5. Target state

### 5.1 High-level shape

```
                    S3 client (aws CLI / boto3 / rclone / browser)
                                  │
                          S3 REST over HTTP
                    (SigV4 header or presigned URL)
                                  │
                                  ▼
                   ┌──────────────────────────────┐
                   │        internal/s3api        │
                   │  routing, SigV4 verify,      │
                   │  XML responses, error codes  │
                   └───────────┬──────────────────┘
                               │
                   ┌───────────▼──────────────────┐
                   │       internal/object        │
                   │  bucket + object + multipart  │
                   │  services, business rules     │
                   └───────────┬──────────────────┘
                               │
        ┌──────────────────────┼──────────────────────┐
        ▼                      ▼                      ▼
┌───────────────┐      ┌───────────────┐      ┌───────────────┐
│ internal/store│      │ internal/metadata     │ internal/node │
│ chunk/EC/place│      │ + sqlite (SQL only)   │ health/quota  │
└───────┬───────┘      └───────────────┘      └───────┬───────┘
        │                                             │
        └──────────────► internal/provider ◄───────────┘
                                 │
                   ┌─────────────┴─────────────┐
                   ▼                           ▼
          localfs (primary)            gdrive (optional)
          one or more dirs             hybrid/legacy
```

### 5.2 What "S3-compatible" means here

Compatibility is judged by whether standard clients work **unchanged**:

- `aws s3api` / `aws s3 cp`
- `boto3` client/resource
- `rclone` with `type = s3, provider = Other`
- `restic` with an S3 backend
- Common SDKs (Go, Python, JS) pointed at a custom endpoint

We implement **path-style addressing**: the bucket is the first path segment,
`http://host:port/my-bucket/my/key`. This avoids wildcard DNS and TLS wildcard
certificates, which is the right trade-off for a self-hosted service.

### 5.3 Deployment target

- One static binary (`CGO_ENABLED=0`), `arm64` and `amd64`.
- One data directory containing the SQLite DB and all object bytes.
- Docker image with a single volume, no database container.
- Idle memory target `< 100 MiB`, modest load `< 400 MiB`.

---

## 6. Concept mapping

The existing domain model maps almost one-to-one onto S3 concepts. This is the
key insight that makes the pivot cheap.

| Distributed-drive | S3 object storage | Change needed |
| --- | --- | --- |
| `User` + Google subject | `Account` identified by access key | Replace identity source |
| Session cookie | SigV4 signature per request | Remove sessions |
| `Pool` (K, M, chunk size, encrypted) | `Bucket` (same settings) | Rename + add bucket name rules |
| `Node` (Drive account) | `Drive` / local directory | Provider becomes localfs |
| `File` (name, size, hash) | `Object` (key, size, ETag) | `Name` → `Key`, relax to 1024 bytes |
| `Chunk` (stripe, index, hash) | `Shard` (unchanged) | Internal only |
| `File.ContentHash` | `Object.ETag` | ETag formatting rules (§8.3) |
| `FileStatus` | Internal upload state | Add multipart states |
| Google OAuth consent | Access/secret key pair | New credential model |

### 6.1 Naming decision

We keep the internal Go identifiers (`Pool`, `Node`, `File`, `Chunk`) for now
to avoid a big-bang rename. The **external S3 API** uses bucket/object/part
vocabulary. A later cleanup can rename the Go types without changing behavior.
This is a deliberate choice to keep each phase small and reviewable.

---

## 7. Target architecture

### 7.1 New packages

```
internal/
  s3api/          HTTP layer: router, SigV4 verification, XML/error responses
    router.go       chi routes for all S3 operations
    auth.go         SigV4 header + presigned query verification
    error.go        S3 error codes → HTTP status + XML
    xml.go          response marshalling helpers
    bucket.go       bucket handlers
    object.go       object handlers
    multipart.go    multipart handlers

  object/          business logic (provider-agnostic)
    service.go      ObjectService interface
    buckets.go      bucket CRUD + name validation
    objects.go      put/get/head/delete/list, ETag, range, conditionals
    multipart.go    create/uploadpart/complete/abort
    keys.go         access key generation + secret hashing

  sigv4/           pure signature logic (no HTTP dependency)
    sign.go         canonical request, string-to-sign, signature derivation
    verify.go       request verification, skew check, credential lookup
```

### 7.2 Package boundaries

- `sigv4` is pure: it takes a canonicalized request description and credentials,
  returns a signature. It has no knowledge of chi or the database.
- `s3api` owns HTTP details: reading the body, canonicalizing headers, writing
  XML, mapping domain errors to S3 error codes.
- `object` owns rules: bucket naming, key validation, ETag semantics, multipart
  state machine. It calls the existing `store` engine for the actual bytes.
- `store` remains unchanged in its public API; it receives an object name string
  (the S3 key) and streams bytes.

### 7.3 Required changes to `internal/store`

The store engine is generic but makes a few assumptions that S3 violates:

| Assumption today | S3 requirement | Change |
| --- | --- | --- |
| `File.Name` ≤ 128 chars | S3 keys up to 1024 UTF-8 bytes | Raise `MaxNameLength` for object keys or bypass validation for S3-created files |
| File names are simple strings | Keys contain `/` and arbitrary UTF-8 | Treat `Name` as an opaque key; no path interpretation |
| Upload input has `Name`, `Size` | S3 `PutObject` may omit `Content-Length` (chunked) | Add `SizeUnknown` path or require known size (see §14 risk) |
| `ContentHash` is plain hex SHA-256 | S3 ETag for multipart is `<md5>-<n>` | Store ETag separately (§9) |
| `Upload` creates one `File` per call | Multipart needs staged parts | Add multipart-aware entry points |

These are additive. The existing `/api` routes keep working unchanged.

---

## 8. Authentication: SigV4

### 8.1 Credential model

- An `Account` owns one or more `Credential` rows: `access_key_id` (public,
  e.g. `DD0ABC123...`) and `secret_key` (private, stored hashed with a slow
  KDF or HMAC using a master key — never plaintext).
- Credentials are global, not per bucket in V1. A credential grants access to
  all buckets owned by its account. Per-bucket scoping is a V2 concern.
- On each request, `s3api` extracts the access key from the `Authorization`
  header (or `X-Amz-Credential` query), looks up the secret, verifies the
  signature, and attaches the `Account` to the request context.

### 8.2 Signature algorithm

SigV4 signs a canonical request. Implementation steps in `sigv4/sign.go`:

```
1. CanonicalRequest =
     HTTPMethod + "\n" +
     CanonicalURI + "\n" +
     CanonicalQueryString + "\n" +
     CanonicalHeaders + "\n" +
     SignedHeaders + "\n" +
     HexEncode(SHA256(payload))

2. StringToSign =
     "AWS4-HMAC-SHA256" + "\n" +
     Timestamp + "\n" +
     CredentialScope + "\n" +        // date/region/service/aws4_request
     HexEncode(SHA256(CanonicalRequest))

3. kDate    = HMAC("AWS4" + secret, date)
   kRegion  = HMAC(kDate, region)
   kService = HMAC(kRegion, service)   // "s3"
   kSigning = HMAC(kService, "aws4_request")
   signature = HexEncode(HMAC(kSigning, StringToSign))
```

Verification:

- Parse `Authorization: AWS4-HMAC-SHA256 Credential=..., SignedHeaders=..., Signature=...`.
- **Canonical headers** must include `host`; AWS SDKs also sign
  `x-amz-date` and `x-amz-content-sha256`. We accept any set of signed headers
  as long as `host` is present.
- Reject requests with clock skew > 5 minutes from server time.
- Compare signatures with `crypto/subtle.ConstantTimeCompare`.
- For presigned URLs, the signature is in `X-Amz-Signature` and the timestamp
  in `X-Amz-Date`; `X-Amz-Expires` bounds validity (max 7 days).

### 8.3 Region and service constants

- Region: configurable, default `us-east-1`. AWS CLI defaults to `us-east-1`
  for custom endpoints, which is why this is the default.
- Service: always `s3`.
- Both are accepted from any value in the credential scope (we verify the
  signature, not the literal region), but the canonical scope must match the
  configured region to avoid confusion.

---

## 9. Data model and schema

### 9.1 New migration: `0006_object_store.sql`

```sql
CREATE TABLE accounts (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE credentials (
    access_key  TEXT PRIMARY KEY,
    account_id  TEXT NOT NULL REFERENCES accounts(id),
    secret_hash TEXT NOT NULL,        -- HMAC(masterKey, secret), hex
    created_at  INTEGER NOT NULL,
    revoked_at  INTEGER
);

-- Buckets are the existing pools with an S3-visible name.
ALTER TABLE pools ADD COLUMN bucket_name TEXT;
CREATE UNIQUE INDEX idx_pools_bucket_name ON pools(bucket_name)
    WHERE bucket_name IS NOT NULL;

-- Objects extend files with S3 metadata.
ALTER TABLE files ADD COLUMN object_key TEXT;
ALTER TABLE files ADD COLUMN etag TEXT;
ALTER TABLE files ADD COLUMN content_type TEXT;
ALTER TABLE files ADD COLUMN version_id TEXT;
CREATE UNIQUE INDEX idx_files_object_key ON files(pool_id, object_key)
    WHERE object_key IS NOT NULL AND status != 'deleting';

-- Multipart uploads and parts.
CREATE TABLE multipart_uploads (
    id           TEXT PRIMARY KEY,
    pool_id      TEXT NOT NULL REFERENCES pools(id),
    object_key   TEXT NOT NULL,
    account_id   TEXT NOT NULL REFERENCES accounts(id),
    content_type TEXT,
    created_at   INTEGER NOT NULL
);

CREATE TABLE multipart_parts (
    upload_id   TEXT NOT NULL REFERENCES multipart_uploads(id) ON DELETE CASCADE,
    part_number INTEGER NOT NULL,
    size        INTEGER NOT NULL,
    etag        TEXT NOT NULL,
    remote_id   TEXT NOT NULL,          -- opaque provider object id
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (upload_id, part_number)
);
```

### 9.2 Ownership

- Every bucket belongs to exactly one account. `pool.user_id` is reused as the
  account id, so existing tenant scoping remains intact.
- Every object inherits its bucket's owner. S3 requests are authorized by
  checking that the authenticated account owns the addressed bucket.
- Cross-account access returns `404 NoSuchBucket` or `404 NoSuchKey`, never
  `403`, matching the existing tenancy rule.

### 9.3 ETag rules

- Single-part `PutObject`: ETag is the hex MD5 of the object bytes. AWS SDKs
  expect this. We compute it while streaming (MD5 is cheap; SHA-256 remains the
  integrity hash).
- Multipart `CompleteMultipartUpload`: ETag is `<hex-of-concatenated-part-md5s>-<partCount>`,
  matching S3.
- The `ETag` response header includes surrounding quotes.

---

## 10. API surface

### 10.1 Must-have for V1

| S3 operation | Method + path pattern | Notes |
| --- | --- | --- |
| `ListBuckets` | `GET /` | XML `ListAllMyBucketsResult` |
| `CreateBucket` | `PUT /{bucket}` | Path-style |
| `DeleteBucket` | `DELETE /{bucket}` | Must be empty |
| `HeadBucket` | `HEAD /{bucket}` | `200`/`404` |
| `PutObject` | `PUT /{bucket}/{key}` | Streams to store engine |
| `GetObject` | `GET /{bucket}/{key}` | Supports `Range` |
| `HeadObject` | `HEAD /{bucket}/{key}` | Metadata only |
| `DeleteObject` | `DELETE /{bucket}/{key}` | `204` |
| `ListObjectsV2` | `GET /{bucket}?list-type=2` | prefix, delimiter, max-keys, continuation-token, CommonPrefixes |
| `CreateMultipartUpload` | `POST /{bucket}/{key}?uploads` | Returns `UploadId` |
| `UploadPart` | `PUT /{bucket}/{key}?partNumber=N&uploadId=X` | Returns `ETag` |
| `CompleteMultipartUpload` | `POST /{bucket}/{key}?uploadId=X` | XML part list |
| `AbortMultipartUpload` | `DELETE /{bucket}/{key}?uploadId=X` | `204` |
| `ListParts` | `GET /{bucket}/{key}?uploadId=X` | For cleanup clients |
| `ListMultipartUploads` | `GET /{bucket}?uploads` | For cleanup clients |

### 10.2 HTTP semantics (V1)

- `ETag`, `Last-Modified`, `Content-Type`, `Content-Length` on all object
  responses.
- `Range: bytes=start-end` on `GetObject` → `206 Partial Content`,
  `Content-Range`, `Accept-Ranges: bytes`.
- `If-None-Match` / `If-Match` with `*` and exact ETag values.
- `x-amz-content-sha256` verification when present.
- `Content-MD5` verification when present.
- CORS `OPTIONS` preflight and `Access-Control-Allow-*` headers.
- `x-amz-request-id` and `x-amz-id-2` response headers (reuse existing request
  id middleware).

### 10.3 Presigned URLs (V1)

- `GET` presigned URL for download.
- `PUT` presigned URL for upload.
- Query parameters: `X-Amz-Algorithm`, `X-Amz-Credential`, `X-Amz-Date`,
  `X-Amz-Expires`, `X-Amz-SignedHeaders`, `X-Amz-Signature`.

### 10.4 S3 error format

All errors use the S3 XML envelope:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<Error>
  <Code>NoSuchKey</Code>
  <Message>The specified key does not exist.</Message>
  <Key>my/key.txt</Key>
  <RequestId>01H...</RequestId>
</Error>
```

Status codes: `400 InvalidArgument`, `403 SignatureDoesNotMatch`,
`404 NoSuchBucket` / `NoSuchKey`, `409 BucketNotEmpty`,
`500 InternalError`, `501 NotImplemented` for deferred operations.

### 10.5 Deferred to V2

`CopyObject`, versioning (`GetBucketVersioning`, `PutBucketVersioning`,
`ListObjectVersions`), lifecycle, tagging, ACLs, bucket policies, SSE, object
lock, `SelectObjectContent`, virtual-hosted-style addressing.

---

## 11. Implementation phases

Each phase leaves the tree green (`make check`) and is independently
committable.

### Phase 0 — Clean baseline

**Goal:** A clean git tree to start from.

- Commit or set aside the pending auth/provision/tenant diff.
- Verify `make check` and `make test-race` pass.
- **Deliverable:** clean tree.
- **Gate:** `git status` clean; `make check` passes.

### Phase 1 — Schema and account model

**Goal:** Persistence for accounts, credentials, buckets-as-pools, objects-as-files,
and multipart state.

- Add migration `0006_object_store.sql`.
- Extend `internal/metadata` with `Account`, `Credential`, `MultipartUpload`,
  `MultipartPart` types and `Store` methods.
- Add SQLite implementations and tests using the real database.
- **Deliverable:** schema + Store methods + tests.
- **Gate:** `go test ./internal/metadata/... ./internal/db/migrate/...`.

### Phase 2 — SigV4

**Goal:** Verify AWS SigV4 signatures.

- Implement `internal/sigv4` with canonicalization and signature derivation.
- Add tests with known-answer vectors from AWS documentation and real SDK
  requests.
- Implement credential generation (`dd adm create-key`) and secret hashing.
- **Deliverable:** `sigv4` package + key management.
- **Gate:** a `boto3` request with a valid signature is accepted; a tampered
  one is rejected with `403 SignatureDoesNotMatch`.

### Phase 3 — S3 HTTP skeleton + bucket operations

**Goal:** Standard clients can list and manage buckets.

- Add `internal/s3api` router mounted at `/` alongside existing `/health` and
  `/api`.
- Implement `ListBuckets`, `CreateBucket`, `DeleteBucket`, `HeadBucket`.
- Implement S3 XML errors and request-id headers.
- **Deliverable:** bucket CRUD over S3 API.
- **Gate:** `aws s3api create-bucket`, `list-buckets`, `head-bucket`,
  `delete-bucket` all succeed against a local run.

### Phase 4 — Object operations

**Goal:** Put/Get/Head/Delete/List objects.

- Implement `PutObject` by calling `store.Store.Upload` with the S3 key as name.
- Implement `GetObject`/`HeadObject` via `store.Store.Download` (metadata only
  for HEAD).
- Implement `DeleteObject` (see §14 for the current 501 gap in `fileapi`).
- Implement `ListObjectsV2` with prefix/delimiter/pagination.
- Add `ETag` (MD5) computation, `Content-Type`, timestamps.
- **Deliverable:** full basic object CRUD.
- **Gate:** `aws s3 cp`, `aws s3 ls`, and `boto3.put_object/get_object` round-trip
  with matching SHA-256.

### Phase 5 — HTTP semantics

**Goal:** Real-world clients work reliably.

- `Range` requests with `206`.
- Conditional requests (`If-Match`, `If-None-Match`).
- `x-amz-content-sha256` and `Content-MD5` verification.
- CORS preflight + headers.
- **Deliverable:** compatibility hardening.
- **Gate:** `rclone copy` and a browser fetch with CORS both work; truncated
  upload is rejected.

### Phase 6 — Multipart upload

**Goal:** Large objects and sync tools work.

- Implement the multipart state machine in `internal/object/multipart.go`.
- Parts stored as provider objects via `StorageNode.Upload`; on complete,
  assemble by streaming parts into `store.Store.Upload` as one object (or
  record parts as shards — see §14 decision).
- Implement `ListParts` and `ListMultipartUploads` so `rclone`/`aws s3 sync`
  can clean up.
- **Deliverable:** multipart API.
- **Gate:** `aws s3 cp --threshold` and `rclone` large-file upload succeed;
  `AbortMultipartUpload` removes parts.

### Phase 7 — Presigned URLs

**Goal:** Browser direct upload/download.

- Add query-string SigV4 verification to `s3api/auth.go`.
- Expose `X-Amz-*`, enforce `X-Amz-Expires`.
- **Deliverable:** presigned GET and PUT.
- **Gate:** a `boto3.generate_presigned_url` link works in `curl` and expires
  correctly.

### Phase 8 — Redundancy across local drives

**Goal:** Make erasure coding useful in the new world.

- Configure multiple `localfs` roots as nodes in a bucket's pool.
- Verify the existing `store` engine places shards across them and repairs
  after a simulated disk loss.
- Add a development command to simulate a failing drive.
- **Deliverable:** multi-drive EC path documented and tested.
- **Gate:** upload with K=4/M=2 across six directories, remove two, download
  still produces the correct SHA-256; repair restores redundancy.

### Phase 9 — Admin CLI and configuration

**Goal:** Operator ergonomics.

- `dd adm create-account`, `dd adm create-key`, `dd adm list-buckets`.
- Environment variables: `DD_S3_REGION`, `DD_S3_ACCESS_KEY_MASTER`,
  `DD_STORAGE_LOCAL_ROOTS` (comma-separated), `DD_BUCKET_DEFAULT_K/M/CHUNK_SIZE`.
- Update `.env.example`, `docs/configuration.md`, `README.md`.
- **Deliverable:** usable operator workflow.
- **Gate:** a fresh deployment can be configured and used following docs only.

### Phase 10 — Integration and end-to-end tests

**Goal:** Prove compatibility.

- Go integration tests using `boto3`-equivalent HTTP requests (or the AWS SDK
  for Go) against a live test server.
- End-to-end matrix: upload → download → SHA-256 match; upload → fail drives →
  download → match; multipart; presigned; range; list pagination.
- **Deliverable:** compatibility test suite.
- **Gate:** `make test-race` green; `./scripts/s3-compat.sh` green.

### Phase 11 — Deployment and docs

**Goal:** Ship it.

- Dockerfile: single binary, one volume, no DB service.
- `docker-compose.yml` simplified for S3 mode.
- Rewrite `README.md` as an S3 object store README.
- Keep `docs/architecture.md` updated with the new layers.
- **Deliverable:** production-ready deployment story.
- **Gate:** `docker compose up` and a clean `aws s3` workflow on a fresh
  container.

---

## 12. Testing strategy

### 12.1 Unit tests

- `sigv4`: canonicalization and known-answer signatures.
- `object`: bucket/key validation, ETag formatting, multipart state transitions.
- `metadata/sqlite`: all new Store methods against a real in-memory database.
- `s3api`: XML error mapping, header parsing, conditional evaluation.

### 12.2 Integration tests

- Real SQLite, real localfs provider, real HTTP server on a random port.
- Use the AWS SDK for Go (`aws-sdk-go-v2`) as a test client to prove real SDK
  compatibility, or hand-rolled SigV4 requests where the SDK is too heavy.
- Standard clients: `aws s3api`, `boto3`, `rclone` run from a script in CI or
  locally.

### 12.3 End-to-end matrix

| Test | Steps | Expected |
| --- | --- | --- |
| Round-trip | put → get → hash | SHA-256 identical |
| Degraded read | put → remove M drives → get | correct bytes |
| Over-failure | put → remove M+1 drives → get | `503`/unrepairable, never corrupt |
| Repair | degrade → repair → scrub | healthy, all shards verified |
| Multipart | multipart upload large file → get | correct bytes + correct ETag |
| Presigned | generate PUT URL → curl → GET URL | works then expires |
| Range | get with `Range` | `206` with correct slice |
| Tenancy | account A reads account B's bucket | `404`, no leak |

### 12.4 Race detector

`make test-race` remains mandatory: the HTTP server, ULID generator, and store
are concurrent by design.

---

## 13. Migration from the current deployment

### 13.1 Fresh deployment (recommended)

Start with an empty data directory. Migration 0001–0006 apply in order. Create
an account and key, then create buckets.

### 13.2 Existing database

Migration 0005 already refuses to upgrade a database with storage rows. For a
development instance, delete `data/distributed-drive.db` and start fresh. For
anything with real data, treat the old service as a separate deployment: export
files through the old API, re-upload them into the new S3 service, and retire
the old instance. There is no in-place path, by design.

### 13.3 Backward compatibility during development

The `/api/*` routes stay mounted through Phase 10. They continue to work
against the same pool/file/chunk rows, now interpreted as buckets/objects.
This lets the old frontend (if built later) and S3 clients coexist. Removing
`/api/*` is a final cleanup after the S3 surface is proven.

---

## 14. Risks and open decisions

| Risk / decision | Impact | Mitigation / recommendation |
| --- | --- | --- |
| `Content-Length` missing from browser `ReadableStream` | Browsers may not send it; SigV4 presigned PUT from a browser often uses chunked encoding | Keep a spool-free path by treating chunk size as fixed (already true); add `aws-chunked` decoding or require known size for presigned PUT in V1 |
| Multipart + EC interaction | Parts are already shardable; assembling then re-sharding doubles work | Simplest V1: store each part as a regular object's shards, then concatenate via a streaming join at completion; or defer EC for multipart objects |
| ETag for single-part is MD5, but we store SHA-256 | Need both digests | Compute both in one streaming pass; store SHA-256 in `ContentHash`, MD5 in `etag` column |
| Key length / arbitrary bytes | Existing `MaxNameLength = 128` blocks S3 keys | Raise to 1024 for object keys; treat bytes as opaque (no slash interpretation) |
| Delete object currently 501 in `fileapi` | Must implement for S3 | Add `DeleteFile` to the store engine with shard cleanup |
| Multi-drive EC on one host is not real site redundancy | Disk loss only, not host loss | Document honestly; EC protects against drive failure, backups protect against host failure |
| SigV4 clock skew | Rejects legitimate requests from skewed clients | 5-minute tolerance; document NTP requirement |
| Secret key storage | A leaked secret grants full account access | Hash at rest with `DD_S3_ACCESS_KEY_MASTER`; no plaintext; rotation via new key + revoke old |

### Open questions to resolve before Phase 4

1. Should multipart objects use erasure coding, or be plain localfs objects?
2. Do we keep Google Drive as a provider in V1, or remove it entirely?
3. Is `us-east-1` the only accepted region, or do we accept any?

---

## 15. Definition of done

V1 is complete when all of the following are true:

1. A single binary starts with an empty data directory and no external
   services.
2. `aws s3api`, `boto3`, and `rclone` can create buckets, upload, list,
   download, and delete objects against it without configuration shims beyond
   the endpoint URL and path-style flag.
3. Multipart upload works for a file larger than the configured chunk size.
4. Presigned GET and PUT URLs work and expire.
5. Range requests and conditional headers behave per S3.
6. With K+M drives configured, losing M drives still permits downloads with a
   matching SHA-256, and repair restores redundancy.
7. Tenant isolation holds: cross-account reads return `404`, never `403` or
   data.
8. `make check` and `make test-race` pass.
9. Fresh deployment works from `README.md` alone, including Docker.
10. The old Google sign-in and Google Drive code is either removed or clearly
    documented as optional and non-default.

---

## 16. Recommended execution order

Start with **Phase 0 → 1 → 2 → 3** and stop to validate with a real `boto3`
client before committing to object operations. The highest-risk unknowns are
SigV4 canonicalization and SDK expectations; proving those early prevents
building the rest on a broken foundation.

After that, **Phases 4–7** deliver the usable product. **Phases 8–11** add the
differentiators (multi-drive EC) and the shipping story.

---

## Appendix A — Environment variables (proposed)

```text
# S3 API
DD_S3_REGION=us-east-1
DD_S3_ACCESS_KEY_MASTER=          # required: HMAC key for secret hashing
DD_S3_CORS_ALLOW_ORIGIN=*

# Storage
DD_STORAGE_LOCAL_ROOTS=./data/drive-a,./data/drive-b,...   # comma-separated
DD_BUCKET_DEFAULT_DATA_CHUNKS=4
DD_BUCKET_DEFAULT_PARITY_CHUNKS=2
DD_BUCKET_DEFAULT_CHUNK_SIZE=8388608
DD_BUCKET_DEFAULT_ENCRYPTED=true

# Existing (unchanged)
DD_HTTP_ADDR=:8080
DD_DATABASE_PATH=./data/distributed-drive.db
DD_LOG_LEVEL=info
```

## Appendix B — Minimal client configuration examples

**AWS CLI**
```bash
aws configure set aws_access_key_id DD0...
aws configure set aws_secret_access_key ...
aws --endpoint-url http://127.0.0.1:8080 s3api create-bucket --bucket my-bucket
aws --endpoint-url http://127.0.0.1:8080 s3 cp file.txt s3://my-bucket/file.txt
```

**boto3**
```python
import boto3
s3 = boto3.client("s3", endpoint_url="http://127.0.0.1:8080",
                  aws_access_key_id="DD0...", aws_secret_access_key="...")
s3.put_object(Bucket="my-bucket", Key="hello.txt", Body=b"hello")
```

**rclone**
```ini
[dd]
type = s3
provider = Other
endpoint = http://127.0.0.1:8080
access_key_id = DD0...
secret_key = ...
force_path_style = true
```
