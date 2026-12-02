package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

const multipartUploadColumns = `id, pool_id, object_key, account_id, content_type,
	chunk_size, created_at, updated_at`

const (
	existMultipartUploadSQL = `SELECT 1 FROM multipart_uploads WHERE id = ?`

	insertMultipartUploadSQL = `INSERT INTO multipart_uploads (` + multipartUploadColumns + `)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	selectMultipartUploadSQL = `SELECT ` + multipartUploadColumns + ` FROM multipart_uploads
		WHERE id = ?`

	listPoolMultipartUploadsSQL = `SELECT ` + multipartUploadColumns + ` FROM multipart_uploads
		WHERE pool_id = ? ORDER BY created_at ASC, id ASC`

	updateMultipartUploadSQL = `UPDATE multipart_uploads
		SET content_type = ?, updated_at = ? WHERE id = ?`

	deleteMultipartUploadSQL = `DELETE FROM multipart_uploads WHERE id = ?`
)

func (s *Store) CreateMultipartUpload(ctx context.Context, upload metadata.MultipartUpload) error {
	if err := upload.Validate(); err != nil {
		return err
	}
	if err := s.requireExists(ctx, "pool", existPoolSQL, upload.PoolID); err != nil {
		return err
	}
	if err := s.requireExists(ctx, "account", existAccountSQL, upload.AccountID); err != nil {
		return err
	}

	_, err := s.exec(ctx, "create multipart upload", insertMultipartUploadSQL,
		upload.ID, upload.PoolID, upload.ObjectKey, upload.AccountID,
		nullString(upload.ContentType), upload.ChunkSize,
		upload.CreatedAt.UnixNano(), upload.UpdatedAt.UnixNano(),
	)
	return err
}

func (s *Store) GetMultipartUpload(ctx context.Context, id string) (metadata.MultipartUpload, error) {
	upload, err := scanMultipartUpload(
		s.db.QueryRowContext(ctx, selectMultipartUploadSQL, id))
	if errors.Is(err, sql.ErrNoRows) {
		return metadata.MultipartUpload{}, notFound("multipart upload", id)
	}
	if err != nil {
		return metadata.MultipartUpload{}, classify("get multipart upload", err)
	}
	return upload, nil
}

func (s *Store) ListPoolMultipartUploads(ctx context.Context, poolID string) ([]metadata.MultipartUpload, error) {
	if err := s.requireExists(ctx, "pool", existPoolSQL, poolID); err != nil {
		return nil, err
	}

	rows, err := s.query(ctx, "list pool multipart uploads", listPoolMultipartUploadsSQL, poolID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	uploads := make([]metadata.MultipartUpload, 0)
	for rows.Next() {
		upload, err := scanMultipartUpload(rows)
		if err != nil {
			return nil, classify("list pool multipart uploads", err)
		}
		uploads = append(uploads, upload)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list pool multipart uploads", err)
	}
	return uploads, nil
}

func (s *Store) UpdateMultipartUpload(ctx context.Context, upload metadata.MultipartUpload) error {
	if err := upload.Validate(); err != nil {
		return err
	}

	res, err := s.exec(ctx, "update multipart upload", updateMultipartUploadSQL,
		nullString(upload.ContentType), upload.UpdatedAt.UnixNano(), upload.ID,
	)
	if err != nil {
		return err
	}
	return requireOneRow(res, "update multipart upload", "multipart upload", upload.ID)
}

func (s *Store) DeleteMultipartUpload(ctx context.Context, id string) error {
	res, err := s.exec(ctx, "delete multipart upload", deleteMultipartUploadSQL, id)
	if err != nil {
		return err
	}
	return requireOneRow(res, "delete multipart upload", "multipart upload", id)
}

func scanMultipartUpload(row scanner) (metadata.MultipartUpload, error) {
	var (
		upload      metadata.MultipartUpload
		contentType sql.NullString
		createdAt   int64
		updatedAt   int64
	)

	if err := row.Scan(
		&upload.ID, &upload.PoolID, &upload.ObjectKey, &upload.AccountID,
		&contentType, &upload.ChunkSize, &createdAt, &updatedAt,
	); err != nil {
		return metadata.MultipartUpload{}, err
	}

	upload.ContentType = contentType.String
	upload.CreatedAt = unixNanoToTime(createdAt)
	upload.UpdatedAt = unixNanoToTime(updatedAt)
	return upload, nil
}

const multipartPartColumns = `upload_id, part_number, size, etag, sha256, md5,
	remote_id, created_at`

const (
	putMultipartPartSQL = `INSERT INTO multipart_parts (` + multipartPartColumns + `)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (upload_id, part_number) DO UPDATE SET
			size = excluded.size,
			etag = excluded.etag,
			sha256 = excluded.sha256,
			md5 = excluded.md5,
			remote_id = excluded.remote_id,
			created_at = excluded.created_at`

	selectMultipartPartSQL = `SELECT ` + multipartPartColumns + ` FROM multipart_parts
		WHERE upload_id = ? AND part_number = ?`

	listMultipartPartsSQL = `SELECT ` + multipartPartColumns + ` FROM multipart_parts
		WHERE upload_id = ? ORDER BY part_number ASC`

	deleteMultipartPartSQL = `DELETE FROM multipart_parts
		WHERE upload_id = ? AND part_number = ?`
)

func (s *Store) PutMultipartPart(ctx context.Context, part metadata.MultipartPart) error {
	if err := part.Validate(); err != nil {
		return err
	}
	if err := s.requireExists(ctx, "multipart upload", existMultipartUploadSQL, part.UploadID); err != nil {
		return err
	}

	_, err := s.exec(ctx, "put multipart part", putMultipartPartSQL,
		part.UploadID, part.PartNumber, part.Size, part.ETag, part.SHA256,
		part.MD5, part.RemoteID, part.CreatedAt.UnixNano(),
	)
	return err
}

func (s *Store) GetMultipartPart(ctx context.Context, uploadID string, partNumber int) (metadata.MultipartPart, error) {
	part, err := scanMultipartPart(
		s.db.QueryRowContext(ctx, selectMultipartPartSQL, uploadID, partNumber))
	if errors.Is(err, sql.ErrNoRows) {
		return metadata.MultipartPart{}, notFound("multipart part", uploadID)
	}
	if err != nil {
		return metadata.MultipartPart{}, classify("get multipart part", err)
	}
	return part, nil
}

func (s *Store) ListMultipartParts(ctx context.Context, uploadID string) ([]metadata.MultipartPart, error) {
	if err := s.requireExists(ctx, "multipart upload", existMultipartUploadSQL, uploadID); err != nil {
		return nil, err
	}

	rows, err := s.query(ctx, "list multipart parts", listMultipartPartsSQL, uploadID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	parts := make([]metadata.MultipartPart, 0)
	for rows.Next() {
		part, err := scanMultipartPart(rows)
		if err != nil {
			return nil, classify("list multipart parts", err)
		}
		parts = append(parts, part)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list multipart parts", err)
	}
	return parts, nil
}

func (s *Store) DeleteMultipartPart(ctx context.Context, uploadID string, partNumber int) error {
	res, err := s.exec(ctx, "delete multipart part", deleteMultipartPartSQL, uploadID, partNumber)
	if err != nil {
		return err
	}
	return requireOneRow(res, "delete multipart part", "multipart part", uploadID)
}

func scanMultipartPart(row scanner) (metadata.MultipartPart, error) {
	var (
		part      metadata.MultipartPart
		createdAt int64
	)

	if err := row.Scan(
		&part.UploadID, &part.PartNumber, &part.Size, &part.ETag, &part.SHA256,
		&part.MD5, &part.RemoteID, &createdAt,
	); err != nil {
		return metadata.MultipartPart{}, err
	}

	part.CreatedAt = unixNanoToTime(createdAt)
	return part, nil
}
