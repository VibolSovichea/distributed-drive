package migrate

import (
	"database/sql"
	"testing"
)

func TestUpgradeFromBaselinePreservesExistingRows(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	m := New(db)

	if err := m.ensureTable(ctx); err != nil {
		t.Fatalf("ensureTable: %v", err)
	}

	available, err := Available()
	if err != nil {
		t.Fatalf("Available: %v", err)
	}

	baseline := int64(3)
	for _, mig := range available {
		if mig.Version > baseline {
			break
		}
		if err := m.apply(ctx, mig); err != nil {
			t.Fatalf("apply baseline migration %s: %v", mig, err)
		}
	}

	s := seedFileAndNodes(t, db)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO chunks (id, file_id, stripe_index, chunk_index, node_id,
			remote_file_id, size, hash, chunk_type, created_at)
		 VALUES ('legacy-chunk', ?, 0, 0, ?, 'legacy-remote', 1234, 'legacy-hash', 'data', 1700000000)`,
		s.fileID, s.nodeA); err != nil {
		t.Fatalf("insert legacy chunk: %v", err)
	}

	applied, err := m.Up(ctx)
	if err != nil {
		t.Fatalf("Up() after baseline error = %v, want nil", err)
	}
	if want := len(available) - int(baseline); applied != want {
		t.Errorf("Up() applied %d migrations, want %d", applied, want)
	}

	t.Run("pools keep their row and gain nullable bucket columns", func(t *testing.T) {
		var bucketName, accountID sql.NullString
		err := db.QueryRowContext(ctx,
			`SELECT bucket_name, account_id FROM pools WHERE id = ?`, s.poolID).
			Scan(&bucketName, &accountID)
		if err != nil {
			t.Fatalf("read pool: %v", err)
		}
		if bucketName.Valid || accountID.Valid {
			t.Errorf("bucket_name/account_id = (%v, %v), want NULL for a legacy pool",
				bucketName, accountID)
		}
	})

	t.Run("files keep their row and gain object metadata defaults", func(t *testing.T) {
		var (
			name         string
			objectKey    sql.NullString
			etag         sql.NullString
			contentType  sql.NullString
			versionID    sql.NullString
			shardLenTail int64
		)
		err := db.QueryRowContext(ctx,
			`SELECT name, object_key, etag, content_type, version_id, shard_len_tail
			 FROM files WHERE id = ?`, s.fileID).
			Scan(&name, &objectKey, &etag, &contentType, &versionID, &shardLenTail)
		if err != nil {
			t.Fatalf("read file: %v", err)
		}
		if name != "one.bin" {
			t.Errorf("file name = %q, want %q", name, "one.bin")
		}
		if objectKey.Valid || etag.Valid || contentType.Valid || versionID.Valid {
			t.Errorf("object metadata = (%v, %v, %v, %v), want all NULL for a legacy file",
				objectKey, etag, contentType, versionID)
		}
		if shardLenTail != 0 {
			t.Errorf("shard_len_tail = %d, want 0 (uniform padding)", shardLenTail)
		}
	})

	t.Run("chunks keep their row and gain zeroed sharding columns", func(t *testing.T) {
		var (
			remoteID     string
			size         int64
			segmentIndex int
			shardLen     int64
		)
		err := db.QueryRowContext(ctx,
			`SELECT remote_file_id, size, segment_index, shard_len
			 FROM chunks WHERE id = 'legacy-chunk'`).
			Scan(&remoteID, &size, &segmentIndex, &shardLen)
		if err != nil {
			t.Fatalf("read legacy chunk: %v", err)
		}
		if remoteID != "legacy-remote" || size != 1234 {
			t.Errorf("legacy chunk = (%q, %d), want (%q, %d)",
				remoteID, size, "legacy-remote", 1234)
		}
		if segmentIndex != 0 {
			t.Errorf("segment_index = %d, want 0 for a legacy chunk", segmentIndex)
		}
		if shardLen != size {
			t.Errorf("shard_len = %d, want it backfilled from the legacy size %d",
				shardLen, size)
		}
	})

	t.Run("new object-store tables accept rows", func(t *testing.T) {
		now := int64(1700000000)
		if _, err := db.ExecContext(ctx,
			`INSERT INTO accounts (id, name, created_at, updated_at) VALUES ('acct', 'team', ?, ?)`,
			now, now); err != nil {
			t.Fatalf("insert account: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO credentials (access_key, account_id, secret_enc, secret_nonce, created_at)
			 VALUES ('DD0TEST', 'acct', X'00', X'01', ?)`, now); err != nil {
			t.Fatalf("insert credential: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO segments (file_id, segment_index, size, sha256, md5, created_at)
			 VALUES (?, 0, 1, 'sha', 'md5', ?)`, s.fileID, now); err != nil {
			t.Fatalf("insert segment: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO file_blobs (file_id, data) VALUES (?, X'00')`, s.fileID); err != nil {
			t.Fatalf("insert file blob: %v", err)
		}
		var blobLen int
		if err := db.QueryRowContext(ctx,
			`SELECT length(data) FROM file_blobs WHERE file_id = ?`, s.fileID).Scan(&blobLen); err != nil {
			t.Fatalf("read file blob: %v", err)
		}
		if blobLen != 1 {
			t.Errorf("file blob length = %d, want 1", blobLen)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO multipart_uploads (id, pool_id, object_key, account_id, chunk_size,
				created_at, updated_at)
			 VALUES ('upload', ?, 'key', 'acct', 1048576, ?, ?)`,
			s.poolID, now, now); err != nil {
			t.Fatalf("insert multipart upload: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO multipart_parts (upload_id, part_number, size, etag, sha256, md5,
				remote_id, created_at)
			 VALUES ('upload', 1, 5, 'etag', 'sha', 'md5', 'remote', ?)`, now); err != nil {
			t.Fatalf("insert multipart part: %v", err)
		}

		if _, err := db.ExecContext(ctx, `DELETE FROM multipart_uploads WHERE id = 'upload'`); err != nil {
			t.Fatalf("delete multipart upload: %v", err)
		}
		var parts int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM multipart_parts WHERE upload_id = 'upload'`).Scan(&parts); err != nil {
			t.Fatalf("count multipart parts: %v", err)
		}
		if parts != 0 {
			t.Errorf("multipart parts after upload delete = %d, want 0 (cascade)", parts)
		}
	})
}
