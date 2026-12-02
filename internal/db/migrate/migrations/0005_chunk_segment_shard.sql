-- Chunks gain a segment index and a per-shard length.
--
-- segment_index places a shard inside one segment of an object, so a
-- multipart object's independently encoded parts never collide on
-- (stripe, index) (ADR-02).
--
-- shard_len is the number of bytes a shard occupies on disk. Interior shards
-- are padded to the chunk size; the final stripe uses ceil(tail/K) rounded to
-- a block boundary (ADR-03). Existing rows are backfilled with their true
-- length, which is the best information the old schema recorded.
--
-- The unique key must include segment_index, and SQLite cannot drop the
-- implicit sqlite_autoindex that enforced the old key, so the table is rebuilt
-- with the documented create/copy/drop/rename procedure. Every foreign key and
-- CHECK is copied verbatim; a silent constraint relaxation would be worse than
-- no migration.
CREATE TABLE chunks_rebuilt (
    id             TEXT    PRIMARY KEY,
    file_id        TEXT    NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    -- Which segment of the object this shard belongs to. Single-part objects
    -- use segment zero.
    segment_index  INTEGER NOT NULL DEFAULT 0 CHECK (segment_index >= 0),
    -- Which stripe within the segment, counting from zero.
    stripe_index   INTEGER NOT NULL DEFAULT 0 CHECK (stripe_index >= 0),
    -- Index within the stripe: 0..K-1 for data, K..K+M-1 for parity.
    chunk_index    INTEGER NOT NULL CHECK (chunk_index >= 0),
    -- NO ACTION, not CASCADE: forgetting a node that still holds chunks would
    -- leave the file silently short of shards.
    node_id        TEXT    NOT NULL REFERENCES nodes (id) ON DELETE NO ACTION,
    remote_file_id TEXT    NOT NULL,
    -- True byte length of the shard payload.
    size           INTEGER NOT NULL CHECK (size >= 0),
    -- On-disk shard length, which may be padded beyond size.
    shard_len      INTEGER NOT NULL DEFAULT 0 CHECK (shard_len >= 0),
    hash           TEXT    NOT NULL,
    chunk_type     TEXT    NOT NULL,
    created_at     INTEGER NOT NULL,
    CHECK (chunk_type IN ('data', 'parity')),
    -- One placement per (segment, stripe, index). This turns a double-placement
    -- bug into a storage-layer error instead of silent redundancy loss.
    UNIQUE (file_id, segment_index, stripe_index, chunk_index)
);

INSERT INTO chunks_rebuilt (
    id, file_id, segment_index, stripe_index, chunk_index, node_id,
    remote_file_id, size, shard_len, hash, chunk_type, created_at
)
SELECT
    id, file_id, 0, stripe_index, chunk_index, node_id,
    remote_file_id, size, size, hash, chunk_type, created_at
FROM chunks;

DROP TABLE chunks;
ALTER TABLE chunks_rebuilt RENAME TO chunks;

CREATE INDEX chunks_node_idx ON chunks (node_id);

-- Reading an object means reading its shards in order: segment, then stripe,
-- then index. Recovery counts the shards of one stripe, which this order also
-- serves.
CREATE INDEX chunks_file_segment_stripe_idx
    ON chunks (file_id, segment_index, stripe_index, chunk_index);
