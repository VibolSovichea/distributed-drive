-- Small objects are stored inline as a single replicated blob instead of a
-- full set of padded shards (Phase 4a, D-2). The blob shares the file row's
-- lifetime, so deleting the file deletes the blob through the cascade.
CREATE TABLE file_blobs (
    file_id TEXT PRIMARY KEY REFERENCES files (id) ON DELETE CASCADE,
    data    BLOB NOT NULL
);
