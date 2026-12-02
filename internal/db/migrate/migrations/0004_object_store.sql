-- Object-store metadata: accounts, credentials, S3 buckets, multipart state,
-- and segments.
--
-- This is the pivot's 0006_object_store migration, renumbered because this
-- repository only has migrations 0001-0003 (there is no pre-existing tenant
-- scoping migration). ADR-01 (encrypted secrets), ADR-02 (segments), and
-- ADR-04 (fixed multipart chunk size) are applied here.

CREATE TABLE accounts (
    id         TEXT    PRIMARY KEY,
    name       TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- SigV4 derives the signing key from the raw secret, so the secret is
-- encrypted at rest rather than hashed (ADR-01). The AEAD key comes from
-- DD_S3_ACCESS_KEY_MASTER and never lives in this database.
CREATE TABLE credentials (
    access_key   TEXT    PRIMARY KEY,
    account_id   TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    secret_enc   BLOB    NOT NULL,
    secret_nonce BLOB    NOT NULL,
    created_at   INTEGER NOT NULL,
    revoked_at   INTEGER
);

CREATE INDEX credentials_account_idx ON credentials (account_id);

-- A bucket is a pool with an S3-visible name and an owner. account_id is
-- nullable so pre-existing admin pools survive the migration; S3-created
-- buckets always set it.
ALTER TABLE pools ADD COLUMN bucket_name TEXT;
ALTER TABLE pools ADD COLUMN account_id TEXT REFERENCES accounts (id);

CREATE UNIQUE INDEX idx_pools_bucket_name ON pools (bucket_name)
    WHERE bucket_name IS NOT NULL;
CREATE INDEX idx_pools_account ON pools (account_id)
    WHERE account_id IS NOT NULL;

-- An object is a file with S3 metadata. shard_len_tail records the final
-- stripe's shard length for ADR-03.
ALTER TABLE files ADD COLUMN object_key TEXT;
ALTER TABLE files ADD COLUMN etag TEXT;
ALTER TABLE files ADD COLUMN content_type TEXT;
ALTER TABLE files ADD COLUMN version_id TEXT;
ALTER TABLE files ADD COLUMN shard_len_tail INTEGER NOT NULL DEFAULT 0;

-- One live object per (bucket, key). Rows being deleted are excluded so the
-- delete can proceed without a uniqueness fight.
CREATE UNIQUE INDEX idx_files_object_key ON files (pool_id, object_key)
    WHERE object_key IS NOT NULL AND status != 'deleting';
CREATE INDEX idx_files_object_key_lookup ON files (pool_id, object_key)
    WHERE object_key IS NOT NULL;

-- Multipart uploads. The chunk size is fixed at creation so every part is
-- encoded the same way (ADR-02, ADR-04).
CREATE TABLE multipart_uploads (
    id           TEXT    PRIMARY KEY,
    pool_id      TEXT    NOT NULL REFERENCES pools (id) ON DELETE CASCADE,
    object_key   TEXT    NOT NULL,
    account_id   TEXT    NOT NULL REFERENCES accounts (id),
    content_type TEXT,
    chunk_size   INTEGER NOT NULL CHECK (chunk_size > 0),
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);

CREATE INDEX multipart_uploads_pool_idx ON multipart_uploads (pool_id, object_key);
CREATE INDEX multipart_uploads_account_idx ON multipart_uploads (account_id);
CREATE INDEX multipart_uploads_created_idx ON multipart_uploads (created_at);

CREATE TABLE multipart_parts (
    upload_id   TEXT    NOT NULL REFERENCES multipart_uploads (id) ON DELETE CASCADE,
    part_number INTEGER NOT NULL CHECK (part_number > 0),
    size        INTEGER NOT NULL CHECK (size >= 0),
    etag        TEXT    NOT NULL,
    -- The part's own digests. sha256 is the integrity hash; md5 feeds the
    -- composite ETag (md5-of-md5s-N).
    sha256      TEXT    NOT NULL,
    md5         TEXT    NOT NULL,
    remote_id   TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (upload_id, part_number)
);

-- An object is an ordered list of segments (ADR-02). Each part becomes one
-- segment; completion only writes this list and never re-encodes bytes.
CREATE TABLE segments (
    file_id       TEXT    NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    segment_index INTEGER NOT NULL CHECK (segment_index >= 0),
    size          INTEGER NOT NULL CHECK (size >= 0),
    sha256        TEXT    NOT NULL DEFAULT '',
    md5           TEXT    NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    PRIMARY KEY (file_id, segment_index)
);
