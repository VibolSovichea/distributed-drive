package store

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/chunker"
	"github.com/VibolSovichea/distributed-drive/internal/crypto"
	"github.com/VibolSovichea/distributed-drive/internal/ec"
	"github.com/VibolSovichea/distributed-drive/internal/id"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/placement"
	"github.com/VibolSovichea/distributed-drive/internal/provider"
)

const DefaultInlineThreshold int64 = 64 << 10

var (
	ErrNoUsableNodes = errors.New("store: the pool cannot hold a stripe")

	ErrUploadTruncated = errors.New("store: the upload ended early")

	ErrFileNotReadable = errors.New("store: the file is not readable in its current state")

	ErrFileCorrupt = errors.New("store: the file does not match its recorded checksum")

	ErrTooFewShards = errors.New("store: too few shards remain to rebuild a stripe")
)

type NodeResolver interface {
	Open(ctx context.Context, node metadata.Node) (provider.StorageNode, error)
}

type Options struct {
	Meta metadata.Store

	Nodes NodeResolver

	Now func() time.Time

	NewID func() string

	ShardConcurrency int

	CipherConfig *crypto.CipherConfig

	// InlineThreshold is the largest object stored as one blob in SQLite.
	// Zero uses DefaultInlineThreshold; a negative value disables inlining.
	InlineThreshold int64
}

type Store struct {
	meta  metadata.Store
	nodes NodeResolver

	now             func() time.Time
	newID           func() string
	concurr         int
	cipher          *crypto.CipherConfig
	inlineThreshold int64
}

func New(opts Options) (*Store, error) {
	if opts.Meta == nil {
		return nil, errors.New("store: a metadata store is required")
	}
	if opts.Nodes == nil {
		return nil, errors.New("store: a node resolver is required")
	}

	s := &Store{
		meta:    opts.Meta,
		nodes:   opts.Nodes,
		now:     opts.Now,
		newID:   opts.NewID,
		concurr: opts.ShardConcurrency,
		cipher:  opts.CipherConfig,
	}
	if s.now == nil {
		s.now = nowFunc
	}
	if s.newID == nil {
		s.newID = id.New
	}
	if s.concurr < 1 {
		s.concurr = 4
	}
	if s.cipher == nil {
		s.cipher = &crypto.CipherConfig{}
	}

	s.inlineThreshold = opts.InlineThreshold
	if s.inlineThreshold == 0 {
		s.inlineThreshold = DefaultInlineThreshold
	}
	if s.inlineThreshold < 0 {
		s.inlineThreshold = 0
	}

	return s, nil
}

type UploadInput struct {
	PoolID string

	Name string

	// ObjectKey is the S3 key for this object. It is empty for admin-only
	// uploads.
	ObjectKey string

	ContentType string

	Source io.Reader

	Size int64
}

type uploadProgress struct {
	total int64

	tailLen int64

	stripes int

	digest hash.Hash
}

func (s *Store) Upload(ctx context.Context, in UploadInput) (metadata.File, error) {
	pool, err := s.meta.GetPool(ctx, in.PoolID)
	if err != nil {
		return metadata.File{}, fmt.Errorf("store: load the pool: %w", err)
	}
	if in.Name == "" {
		return metadata.File{}, fmt.Errorf("store: %w: a file name is required", metadata.ErrInvalid)
	}
	if in.Source == nil {
		return metadata.File{}, fmt.Errorf("store: %w: a source is required", metadata.ErrInvalid)
	}

	params := ec.Params{Data: pool.DataChunks, Parity: pool.ParityChunks}
	codec, err := ec.New(params)
	if err != nil {
		return metadata.File{}, fmt.Errorf("store: the pool's erasure parameters are unusable: %w", err)
	}

	splitter, err := chunker.NewSplitter(pool.ChunkSize)
	if err != nil {
		return metadata.File{}, fmt.Errorf("store: the pool's chunk size is unusable: %w", err)
	}

	file := metadata.File{
		ID:           s.newID(),
		PoolID:       pool.ID,
		Name:         in.Name,
		ObjectKey:    in.ObjectKey,
		ChunkSize:    pool.ChunkSize,
		DataChunks:   pool.DataChunks,
		ParityChunks: pool.ParityChunks,
		Encrypted:    pool.Encrypted && s.cipher.Enabled(),
		Status:       metadata.FileStatusUploading,
		CreatedAt:    s.now(),
	}
	file.UpdatedAt = file.CreatedAt
	if err := s.meta.CreateFile(ctx, file); err != nil {
		return metadata.File{}, fmt.Errorf("store: record the file: %w", err)
	}

	source, inline, err := s.inlineCandidate(in.Source, in.Size)
	if err != nil {
		return metadata.File{}, err
	}
	if inline != nil {
		return s.commitInline(ctx, file, inline)
	}
	in.Source = source

	progress, err := s.uploadStripes(ctx, in, file, pool, params, codec, splitter)
	if err != nil {
		return metadata.File{}, err
	}

	file.Size = progress.total
	file.ShardLenTail = progress.tailLen
	file.ContentHash = hex.EncodeToString(progress.digest.Sum(nil))
	file.Status = metadata.FileStatusCommitted
	file.UpdatedAt = s.now()
	if err := s.meta.UpdateFile(ctx, file); err != nil {
		return metadata.File{}, fmt.Errorf("store: commit the file: %w", err)
	}

	return file, nil
}

// inlineCandidate peeks at the start of a source. A non-nil blob means the
// whole object is small enough to store inline; a non-nil reader is the source
// to continue with otherwise.
func (s *Store) inlineCandidate(source io.Reader, size int64) (io.Reader, []byte, error) {
	if s.inlineThreshold <= 0 || size >= s.inlineThreshold {
		return source, nil, nil
	}

	buffered := bufio.NewReaderSize(source, int(s.inlineThreshold)+1)
	_, err := buffered.Peek(int(s.inlineThreshold))
	switch {
	case err == nil:
		return buffered, nil, nil
	case errors.Is(err, io.EOF):
		data, readErr := io.ReadAll(buffered)
		if readErr != nil {
			return nil, nil, fmt.Errorf("store: read the inline candidate: %w", readErr)
		}
		if int64(len(data)) < s.inlineThreshold {
			return nil, data, nil
		}
		return bytes.NewReader(data), nil, nil
	default:
		return nil, nil, fmt.Errorf("store: inspect the upload: %w", err)
	}
}

func (s *Store) commitInline(ctx context.Context, file metadata.File, data []byte) (metadata.File, error) {
	stored := data
	if file.Encrypted {
		key, err := crypto.DeriveKey(s.cipher.MasterKey, file.ID)
		if err != nil {
			return metadata.File{}, fmt.Errorf("store: derive file key for an inline object: %w", err)
		}
		stored, err = crypto.EncryptShard(s.cipher.Cipher, key, data, 0, 0)
		if err != nil {
			return metadata.File{}, fmt.Errorf("store: encrypt an inline object: %w", err)
		}
	}

	digest := sha256.Sum256(data)
	file.Size = int64(len(data))
	file.ContentHash = hex.EncodeToString(digest[:])
	file.Status = metadata.FileStatusCommitted
	file.UpdatedAt = s.now()

	err := s.meta.WithTx(ctx, func(ctx context.Context, tx metadata.Store) error {
		if err := tx.PutFileBlob(ctx, file.ID, stored); err != nil {
			return fmt.Errorf("store: record the inline object: %w", err)
		}
		if err := tx.UpdateFile(ctx, file); err != nil {
			return fmt.Errorf("store: commit the inline object: %w", err)
		}
		return nil
	})
	if err != nil {
		return metadata.File{}, err
	}
	return file, nil
}

func (s *Store) uploadStripes(
	ctx context.Context,
	in UploadInput,
	file metadata.File,
	pool metadata.Pool,
	params ec.Params,
	codec ec.Codec,
	splitter *chunker.Splitter,
) (uploadProgress, error) {
	var progress uploadProgress
	progress.digest = sha256.New()

	fullWidth := int(pool.ChunkSize)

	data := make([][]byte, pool.DataChunks)
	for i := range data {
		data[i] = make([]byte, fullWidth)
	}
	parity := params.Alloc(fullWidth)[params.Data:]

	tail := make([]byte, 0, fullWidth*pool.DataChunks)

	shards := make([][]byte, 0, params.Shards())
	sizes := make([]int64, 0, params.Shards())

	sess := newSession(s.nodes, s.meta)

	for stripe := 0; ; stripe++ {

		clearAll(data)
		clearAll(parity)

		tail = tail[:0]
		for filled := 0; filled < pool.DataChunks; filled++ {
			chunk, err := splitter.Next(in.Source)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return progress, fmt.Errorf("store: read stripe %d: %w", stripe, err)
			}

			tail = append(tail, chunk.Data...)
			progress.digest.Write(chunk.Data)
		}

		if len(tail) == 0 {
			break
		}

		layout, err := chunker.Plan(int64(len(tail)), pool.ChunkSize, pool.DataChunks)
		if err != nil {
			return progress, fmt.Errorf("store: plan stripe %d: %w", stripe, err)
		}
		stripeWidth := layout.TailShardLen

		sizes = sizes[:0]
		for i := range pool.DataChunks {
			size := int64(0)
			if i < layout.DataInLast {
				size = stripeWidth
				if i == layout.DataInLast-1 {
					size = layout.LastDataShardSize()
				}
			}
			sizes = append(sizes, size)

			start := i * int(stripeWidth)
			end := start + int(stripeWidth)
			if start < len(tail) {
				if end > len(tail) {
					end = len(tail)
				}
				copy(data[i], tail[start:end])
			}
		}
		for range pool.ParityChunks {
			sizes = append(sizes, stripeWidth)
		}

		shards = shards[:0]
		for i := range data {
			shards = append(shards, data[i][:stripeWidth])
		}
		for i := range parity {
			shards = append(shards, parity[i][:stripeWidth])
		}
		if err := codec.Encode(shards); err != nil {
			return progress, fmt.Errorf("store: encode stripe %d: %w", stripe, err)
		}

		if err := s.writeStripe(ctx, sess, in, file, pool, stripe, shards, sizes, stripeWidth); err != nil {
			return progress, err
		}
		progress.stripes++

		for i := range pool.DataChunks {
			progress.total += sizes[i]
		}

		file.Size = progress.total
		if stripeWidth < pool.ChunkSize {
			progress.tailLen = stripeWidth
		} else {
			progress.tailLen = 0
		}
		file.ShardLenTail = progress.tailLen
		file.UpdatedAt = s.now()
		if err := s.meta.UpdateFile(ctx, file); err != nil {
			return progress, fmt.Errorf("store: record progress after stripe %d: %w", stripe, err)
		}
	}

	if in.Size > 0 && progress.total != in.Size {
		return progress, fmt.Errorf("%w: got %d bytes, the caller promised %d",
			ErrUploadTruncated, progress.total, in.Size)
	}

	return progress, nil
}

type shardResult struct {
	assignment placement.Assignment
	remote     provider.RemoteObject
	err        error
}

func (s *Store) writeStripe(
	ctx context.Context,
	sess *session,
	in UploadInput,
	file metadata.File,
	pool metadata.Pool,
	stripe int,
	shards [][]byte,
	sizes []int64,
	width int64,
) error {

	planned := make([]placement.Shard, 0, len(shards))
	for i := range sizes {
		planned = append(planned, placement.Shard{Stripe: stripe, Index: i, Size: width})
	}

	nodes, err := s.meta.ListPoolNodes(ctx, pool.ID)
	if err != nil {
		return fmt.Errorf("store: list the pool's nodes: %w", err)
	}

	plan, err := placement.Plan(placement.Request{Shards: planned, Nodes: nodes})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoUsableNodes, err)
	}

	results := make([]shardResult, len(plan))
	runConcurrently(len(plan), s.concurr, func(i int) {
		assignment := plan[i]
		result := shardResult{assignment: assignment}

		var fileKey []byte
		if s.cipher.Enabled() && file.Encrypted {
			key, err := crypto.DeriveKey(s.cipher.MasterKey, file.ID)
			if err != nil {
				result.err = fmt.Errorf("store: derive file key: %w", err)
				results[i] = result
				return
			}
			fileKey = key
		}

		remote, err := s.storeShard(ctx, sess, in, file, pool,
			assignment.NodeID, stripe, assignment.Index, shards[assignment.Index], fileKey)
		if err != nil {
			result.err = err
			results[i] = result
			return
		}

		result.remote = remote
		results[i] = result
	})

	written := make([]shardResult, 0, len(results))
	var firstErr error
	for _, r := range results {
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		written = append(written, r)
	}
	if firstErr != nil {
		_ = s.rollback(ctx, sess, written)
		return firstErr
	}

	now := s.now()
	chunks := make([]metadata.Chunk, 0, len(written))
	for _, r := range written {
		shardType := metadata.ChunkTypeParity
		if r.assignment.Index < pool.DataChunks {
			shardType = metadata.ChunkTypeData
		}
		chunks = append(chunks, metadata.Chunk{
			ID:           s.newID(),
			FileID:       file.ID,
			NodeID:       r.assignment.NodeID,
			StripeIndex:  r.assignment.Stripe,
			Index:        r.assignment.Index,
			ChunkType:    shardType,
			RemoteFileID: r.remote.ID,
			Size:         sizes[r.assignment.Index],
			ShardLen:     width,

			Hash:      chunker.Hash(shards[r.assignment.Index]),
			CreatedAt: now,
		})
	}

	if err := s.meta.CreateChunks(ctx, chunks); err != nil {

		_ = s.rollback(ctx, sess, written)
		return fmt.Errorf("store: record stripe %d: %w", stripe, err)
	}

	return nil
}

func (s *Store) rollback(ctx context.Context, sess *session, written []shardResult) error {
	var errs []error
	for _, w := range written {
		if err := sess.delete(ctx, w.assignment.NodeID, w.remote.ID); err != nil {
			errs = append(errs, fmt.Errorf("stripe %d shard %d on node %s: %w",
				w.assignment.Stripe, w.assignment.Index, w.assignment.NodeID, err))
		}
	}
	return errors.Join(errs...)
}

func clearAll(bufs [][]byte) {
	for _, b := range bufs {
		clear(b)
	}
}

func shardName(fileName string, stripe, index int) string {
	return fmt.Sprintf("%s.s%04d.sh%04d", fileName, stripe, index)
}

func shardDescription(fileID, poolID, hash string) string {
	return fmt.Sprintf("distributed-drive file=%s pool=%s sha256=%s", fileID, poolID, hash)
}
