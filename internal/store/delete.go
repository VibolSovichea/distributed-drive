package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

// DeleteFile removes an object idempotently. The file is marked deleting
// before any remote call, so an interrupted delete is visible to the sweep. If
// a shard cannot be removed, the metadata stays in place for a later retry.
func (s *Store) DeleteFile(ctx context.Context, fileID string) error {
	file, err := s.meta.GetFile(ctx, fileID)
	if errors.Is(err, metadata.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: load the file to delete: %w", err)
	}

	if file.Status != metadata.FileStatusDeleting {
		file.Status = metadata.FileStatusDeleting
		file.UpdatedAt = s.now()
		if err := s.meta.UpdateFile(ctx, file); err != nil {
			return fmt.Errorf("store: mark file %s as deleting: %w", fileID, err)
		}
	}

	chunks, err := s.meta.GetFileChunks(ctx, fileID)
	if err != nil {
		return fmt.Errorf("store: load file %s's shards to delete: %w", fileID, err)
	}
	if err := s.deleteShards(ctx, chunks); err != nil {
		return err
	}

	err = s.meta.WithTx(ctx, func(ctx context.Context, tx metadata.Store) error {
		if err := tx.DeleteFileChunks(ctx, fileID); err != nil {
			return fmt.Errorf("store: drop file %s's shard rows: %w", fileID, err)
		}
		if err := tx.DeleteFileSegments(ctx, fileID); err != nil {
			return fmt.Errorf("store: drop file %s's segments: %w", fileID, err)
		}
		if err := tx.DeleteFile(ctx, fileID); err != nil &&
			!errors.Is(err, metadata.ErrNotFound) {
			return fmt.Errorf("store: drop file %s: %w", fileID, err)
		}
		return nil
	})
	return err
}

func (s *Store) deleteShards(ctx context.Context, chunks []metadata.Chunk) error {
	sess := newSession(s.nodes, s.meta)

	var errs []error
	for _, chunk := range chunks {
		if chunk.RemoteFileID == "" {
			continue
		}
		if err := sess.delete(ctx, chunk.NodeID, chunk.RemoteFileID); err != nil {
			errs = append(errs, fmt.Errorf("stripe %d shard %d on node %s: %w",
				chunk.StripeIndex, chunk.Index, chunk.NodeID, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("store: delete shards: %w", errors.Join(errs...))
	}
	return nil
}
