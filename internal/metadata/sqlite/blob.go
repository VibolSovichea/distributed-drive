package sqlite

import (
	"context"
	"database/sql"
	"errors"
)

const putFileBlobSQL = `INSERT INTO file_blobs (file_id, data) VALUES (?, ?)
	ON CONFLICT (file_id) DO UPDATE SET data = excluded.data`

const getFileBlobSQL = `SELECT data FROM file_blobs WHERE file_id = ?`

func (s *Store) PutFileBlob(ctx context.Context, fileID string, data []byte) error {
	if fileID == "" {
		return errMissingID("file")
	}
	_, err := s.exec(ctx, "put file blob", putFileBlobSQL, fileID, data)
	return err
}

func (s *Store) GetFileBlob(ctx context.Context, fileID string) ([]byte, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, getFileBlobSQL, fileID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("file blob", fileID)
	}
	if err != nil {
		return nil, classify("get file blob", err)
	}
	return data, nil
}
