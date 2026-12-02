package sqlite

import (
	"context"
	"database/sql"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

const segmentColumns = `file_id, segment_index, size, sha256, md5, created_at`

const (
	insertSegmentSQL = `INSERT INTO segments (` + segmentColumns + `)
		VALUES (?, ?, ?, ?, ?, ?)`

	listFileSegmentsSQL = `SELECT ` + segmentColumns + ` FROM segments
		WHERE file_id = ? ORDER BY segment_index ASC`

	deleteFileSegmentsSQL = `DELETE FROM segments WHERE file_id = ?`
)

func (s *Store) CreateSegments(ctx context.Context, segments []metadata.Segment) error {
	if len(segments) == 0 {
		return nil
	}

	for _, segment := range segments {
		if err := segment.Validate(); err != nil {
			return err
		}
		if err := s.requireExists(ctx, "file", existFileSQL, segment.FileID); err != nil {
			return err
		}
	}

	return s.inTransaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, segment := range segments {
			_, err := tx.ExecContext(ctx, insertSegmentSQL,
				segment.FileID, segment.Index, segment.Size, segment.SHA256,
				segment.MD5, segment.CreatedAt.UnixNano(),
			)
			if err != nil {
				return classify("create segment", err)
			}
		}
		return nil
	})
}

func (s *Store) ListFileSegments(ctx context.Context, fileID string) ([]metadata.Segment, error) {
	if err := s.requireExists(ctx, "file", existFileSQL, fileID); err != nil {
		return nil, err
	}

	rows, err := s.query(ctx, "list file segments", listFileSegmentsSQL, fileID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	segments := make([]metadata.Segment, 0)
	for rows.Next() {
		var (
			segment   metadata.Segment
			createdAt int64
		)
		if err := rows.Scan(
			&segment.FileID, &segment.Index, &segment.Size, &segment.SHA256,
			&segment.MD5, &createdAt,
		); err != nil {
			return nil, classify("list file segments", err)
		}
		segment.CreatedAt = unixNanoToTime(createdAt)
		segments = append(segments, segment)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list file segments", err)
	}
	return segments, nil
}

func (s *Store) DeleteFileSegments(ctx context.Context, fileID string) error {
	_, err := s.exec(ctx, "delete file segments", deleteFileSegmentsSQL, fileID)
	return err
}
