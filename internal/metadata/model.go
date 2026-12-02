package metadata

import (
	"fmt"
	"time"
)

const (
	MaxShards = 256

	MinChunkSize = 1 << 20

	MaxChunkSize = 512 << 20

	MaxNameLength = 128

	// MaxObjectKeyLength is the S3 object-key limit in bytes. It is separate
	// from MaxNameLength so admin-only names keep their stricter limit.
	MaxObjectKeyLength = 1024
)

type Pool struct {
	ID   string
	Name string

	// BucketName is the S3-visible name. It is empty for a pool that is only
	// reachable through the admin API.
	BucketName string

	// AccountID owns the bucket. It is empty for pre-S3 pools.
	AccountID string

	DataChunks int

	ParityChunks int

	ChunkSize int64

	Encrypted bool

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (p Pool) Validate() error {
	switch {
	case p.Name == "":
		return fmt.Errorf("%w: pool name must not be empty", ErrInvalid)
	case len(p.Name) > MaxNameLength:
		return fmt.Errorf("%w: pool name must be at most %d characters, got %d",
			ErrInvalid, MaxNameLength, len(p.Name))
	case p.DataChunks < 1:
		return fmt.Errorf("%w: data chunks must be at least 1, got %d", ErrInvalid, p.DataChunks)
	case p.ParityChunks < 0:
		return fmt.Errorf("%w: parity chunks must not be negative, got %d", ErrInvalid, p.ParityChunks)
	case p.DataChunks+p.ParityChunks > MaxShards:
		return fmt.Errorf("%w: data chunks plus parity chunks must be at most %d, got %d",
			ErrInvalid, MaxShards, p.DataChunks+p.ParityChunks)
	case p.ChunkSize < MinChunkSize:
		return fmt.Errorf("%w: chunk size must be at least %d bytes, got %d",
			ErrInvalid, int64(MinChunkSize), p.ChunkSize)
	case p.ChunkSize > MaxChunkSize:
		return fmt.Errorf("%w: chunk size must be at most %d bytes, got %d",
			ErrInvalid, int64(MaxChunkSize), p.ChunkSize)
	}
	return nil
}

func (p Pool) ShardsPerStripe() int {
	return p.DataChunks + p.ParityChunks
}

type NodeStatus string

const (
	NodeStatusUnknown NodeStatus = ""

	NodeStatusHealthy NodeStatus = "healthy"

	NodeStatusDegraded NodeStatus = "degraded"

	NodeStatusOffline NodeStatus = "offline"

	NodeStatusFull NodeStatus = "full"

	NodeStatusAuthError NodeStatus = "auth_error"
)

var AllNodeStatuses = []NodeStatus{
	NodeStatusHealthy,
	NodeStatusDegraded,
	NodeStatusOffline,
	NodeStatusFull,
	NodeStatusAuthError,
}

func (s NodeStatus) Valid() bool {
	for _, known := range AllNodeStatuses {
		if s == known {
			return true
		}
	}
	return false
}

func (s NodeStatus) Usable() bool {
	return s == NodeStatusHealthy
}

type Provider string

const (
	ProviderGoogleDrive Provider = "google_drive"

	ProviderLocalFS Provider = "localfs"
)

var AllProviders = []Provider{ProviderGoogleDrive, ProviderLocalFS}

func (p Provider) Valid() bool {
	for _, known := range AllProviders {
		if p == known {
			return true
		}
	}
	return false
}

type Node struct {
	ID   string
	Name string

	Provider Provider

	AccountIdentifier string

	Status NodeStatus

	Capacity int64

	UsedCapacity int64

	LastSeen *time.Time

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (n Node) Available() int64 {
	if n.Capacity <= 0 {
		return 0
	}
	if n.UsedCapacity >= n.Capacity {
		return 0
	}
	return n.Capacity - n.UsedCapacity
}

func (n Node) Validate() error {
	switch {
	case n.ID == "":
		return fmt.Errorf("%w: node id must not be empty", ErrInvalid)
	case n.Name == "":
		return fmt.Errorf("%w: node name must not be empty", ErrInvalid)
	case len(n.Name) > MaxNameLength:
		return fmt.Errorf("%w: node name must be at most %d characters, got %d",
			ErrInvalid, MaxNameLength, len(n.Name))
	case !n.Provider.Valid():
		return fmt.Errorf("%w: unknown provider %q", ErrInvalid, n.Provider)
	case !n.Status.Valid():
		return fmt.Errorf("%w: unknown node status %q", ErrInvalid, n.Status)
	case n.Capacity < 0:
		return fmt.Errorf("%w: capacity must not be negative, got %d", ErrInvalid, n.Capacity)
	case n.UsedCapacity < 0:
		return fmt.Errorf("%w: used capacity must not be negative, got %d", ErrInvalid, n.UsedCapacity)
	case n.Capacity > 0 && n.UsedCapacity > n.Capacity:
		return fmt.Errorf("%w: used capacity %d exceeds capacity %d",
			ErrInvalid, n.UsedCapacity, n.Capacity)
	}
	return nil
}

type FileStatus string

const (
	FileStatusPending FileStatus = "pending"

	FileStatusUploading FileStatus = "uploading"

	FileStatusCommitted FileStatus = "committed"

	FileStatusDegraded FileStatus = "degraded"

	FileStatusDeleting FileStatus = "deleting"
)

var AllFileStatuses = []FileStatus{
	FileStatusPending,
	FileStatusUploading,
	FileStatusCommitted,
	FileStatusDegraded,
	FileStatusDeleting,
}

func (s FileStatus) Valid() bool {
	for _, known := range AllFileStatuses {
		if s == known {
			return true
		}
	}
	return false
}

func (s FileStatus) Complete() bool {
	return s == FileStatusCommitted || s == FileStatusDegraded
}

type ChunkType string

const (
	ChunkTypeData ChunkType = "data"

	ChunkTypeParity ChunkType = "parity"
)

func (t ChunkType) Valid() bool {
	return t == ChunkTypeData || t == ChunkTypeParity
}

type File struct {
	ID     string
	PoolID string
	Name   string

	// ObjectKey is the S3 key. Keys are opaque bytes; there is no path
	// interpretation. It is empty for files that only exist via the admin API.
	ObjectKey string

	// ETag is the S3 entity tag, quoted on the wire. For a single-part upload
	// it is the hex MD5; for multipart it is md5-of-md5s-N.
	ETag string

	ContentType string

	// VersionID is reserved for a later versioning implementation (ADR-11).
	VersionID string

	Size int64

	ContentHash string

	ChunkSize    int64
	DataChunks   int
	ParityChunks int

	// ShardLenTail is the final stripe's shard length (ADR-03). Zero means the
	// object was written with uniform padding.
	ShardLenTail int64

	Encrypted bool

	Status    FileStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (f File) Validate() error {
	switch {
	case f.ID == "":
		return fmt.Errorf("%w: file id must not be empty", ErrInvalid)
	case f.PoolID == "":
		return fmt.Errorf("%w: file must belong to a pool", ErrInvalid)
	case f.Name == "":
		return fmt.Errorf("%w: file name must not be empty", ErrInvalid)
	case len(f.Name) > MaxNameLength:
		return fmt.Errorf("%w: file name must be at most %d characters, got %d",
			ErrInvalid, MaxNameLength, len(f.Name))
	case len(f.ObjectKey) > MaxObjectKeyLength:
		return fmt.Errorf("%w: object key must be at most %d bytes, got %d",
			ErrInvalid, MaxObjectKeyLength, len(f.ObjectKey))
	case f.Size < 0:
		return fmt.Errorf("%w: file size must not be negative, got %d", ErrInvalid, f.Size)
	case f.ShardLenTail < 0:
		return fmt.Errorf("%w: tail shard length must not be negative, got %d",
			ErrInvalid, f.ShardLenTail)
	case f.ChunkSize < MinChunkSize:
		return fmt.Errorf("%w: chunk size must be at least %d bytes, got %d",
			ErrInvalid, int64(MinChunkSize), f.ChunkSize)
	case f.DataChunks < 1:
		return fmt.Errorf("%w: data chunks must be at least 1, got %d", ErrInvalid, f.DataChunks)
	case f.ParityChunks < 0:
		return fmt.Errorf("%w: parity chunks must not be negative, got %d", ErrInvalid, f.ParityChunks)
	case f.DataChunks+f.ParityChunks > MaxShards:
		return fmt.Errorf("%w: data chunks plus parity chunks must be at most %d, got %d",
			ErrInvalid, MaxShards, f.DataChunks+f.ParityChunks)
	case !f.Status.Valid():
		return fmt.Errorf("%w: unknown file status %q", ErrInvalid, f.Status)
	case f.Status == FileStatusCommitted && f.ContentHash == "":
		return fmt.Errorf("%w: a committed file must have a content hash", ErrInvalid)
	}
	return nil
}

func (f File) ShardsPerStripe() int {
	return f.DataChunks + f.ParityChunks
}

func (f File) BytesPerStripe() int64 {
	if f.DataChunks < 1 || f.ChunkSize <= 0 {
		return 0
	}
	return int64(f.DataChunks) * f.ChunkSize
}

func (f File) Stripes() int {
	per := f.BytesPerStripe()
	if per <= 0 || f.Size <= 0 {
		return 0
	}
	return int((f.Size + per - 1) / per)
}

func (f File) DataShardCount() int {
	if f.Size <= 0 || f.ChunkSize <= 0 {
		return 0
	}
	stripes := f.Stripes()
	if stripes == 0 {
		return 0
	}
	tail := f.tailBytes()
	width := f.tailShardWidth()
	return (stripes-1)*f.DataChunks + int((tail+width-1)/width)
}

func (f File) ParityShardCount() int {
	return f.Stripes() * f.ParityChunks
}

func (f File) TotalShardCount() int {
	return f.DataShardCount() + f.ParityShardCount()
}

func (f File) LastDataShardSize() int64 {
	if f.Size <= 0 || f.ChunkSize <= 0 {
		return 0
	}
	stripes := f.Stripes()
	if stripes == 0 {
		return 0
	}
	tail := f.tailBytes()
	width := f.tailShardWidth()
	used := (tail + width - 1) / width
	return tail - (used-1)*width
}

func (f File) tailBytes() int64 {
	if f.Size <= 0 || f.ChunkSize <= 0 || f.DataChunks < 1 {
		return 0
	}
	perStripe := f.ChunkSize * int64(f.DataChunks)
	tail := f.Size % perStripe
	if tail == 0 {
		return perStripe
	}
	return tail
}

func (f File) tailShardWidth() int64 {
	if f.ShardLenTail > 0 && f.ShardLenTail < f.ChunkSize {
		return f.ShardLenTail
	}
	return f.ChunkSize
}

type Chunk struct {
	ID     string
	FileID string
	NodeID string

	// SegmentIndex is the object segment this shard belongs to. Single-part
	// objects use segment zero (ADR-02).
	SegmentIndex int

	StripeIndex int

	Index     int
	ChunkType ChunkType

	RemoteFileID string

	// Size is the true payload length. ShardLen is the on-disk length, which
	// may be padded beyond Size (ADR-03).
	Size     int64
	ShardLen int64

	Hash string

	CreatedAt time.Time
}

func (c Chunk) Validate() error {
	switch {
	case c.ID == "":
		return fmt.Errorf("%w: chunk id must not be empty", ErrInvalid)
	case c.FileID == "":
		return fmt.Errorf("%w: chunk must belong to a file", ErrInvalid)
	case c.NodeID == "":
		return fmt.Errorf("%w: chunk must be placed on a node", ErrInvalid)
	case c.SegmentIndex < 0:
		return fmt.Errorf("%w: chunk segment index must not be negative, got %d",
			ErrInvalid, c.SegmentIndex)
	case c.StripeIndex < 0:
		return fmt.Errorf("%w: chunk stripe index must not be negative, got %d",
			ErrInvalid, c.StripeIndex)
	case c.Index < 0:
		return fmt.Errorf("%w: chunk index must not be negative, got %d", ErrInvalid, c.Index)
	case c.RemoteFileID == "":
		return fmt.Errorf("%w: chunk must record the remote object id", ErrInvalid)
	case c.Size < 0:
		return fmt.Errorf("%w: chunk size must not be negative, got %d", ErrInvalid, c.Size)
	case c.ShardLen < 0:
		return fmt.Errorf("%w: shard length must not be negative, got %d", ErrInvalid, c.ShardLen)
	case c.Hash == "":
		return fmt.Errorf("%w: chunk must record a hash", ErrInvalid)
	case !c.ChunkType.Valid():
		return fmt.Errorf("%w: unknown chunk type %q", ErrInvalid, c.ChunkType)
	}
	return nil
}

// Account owns credentials and buckets. It replaces the Google identity as the
// authorisation principal.
type Account struct {
	ID   string
	Name string

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (a Account) Validate() error {
	switch {
	case a.ID == "":
		return fmt.Errorf("%w: account id must not be empty", ErrInvalid)
	case a.Name == "":
		return fmt.Errorf("%w: account name must not be empty", ErrInvalid)
	case len(a.Name) > MaxNameLength:
		return fmt.Errorf("%w: account name must be at most %d characters, got %d",
			ErrInvalid, MaxNameLength, len(a.Name))
	}
	return nil
}

// Credential is an S3 access key pair. The secret is stored encrypted, never
// hashed, because SigV4 needs the raw value (ADR-01).
type Credential struct {
	AccessKey   string
	AccountID   string
	SecretEnc   []byte
	SecretNonce []byte

	CreatedAt time.Time
	RevokedAt *time.Time
}

func (c Credential) Validate() error {
	switch {
	case c.AccessKey == "":
		return fmt.Errorf("%w: access key must not be empty", ErrInvalid)
	case c.AccountID == "":
		return fmt.Errorf("%w: credential must belong to an account", ErrInvalid)
	case len(c.SecretEnc) == 0:
		return fmt.Errorf("%w: credential must store an encrypted secret", ErrInvalid)
	case len(c.SecretNonce) == 0:
		return fmt.Errorf("%w: credential must store its secret nonce", ErrInvalid)
	}
	return nil
}

func (c Credential) Revoked() bool {
	return c.RevokedAt != nil
}

// Segment is one independently encoded part of an object (ADR-02). A
// single-part object has exactly one segment.
type Segment struct {
	FileID string
	Index  int

	Size   int64
	SHA256 string
	MD5    string

	CreatedAt time.Time
}

func (s Segment) Validate() error {
	switch {
	case s.FileID == "":
		return fmt.Errorf("%w: segment must belong to a file", ErrInvalid)
	case s.Index < 0:
		return fmt.Errorf("%w: segment index must not be negative, got %d", ErrInvalid, s.Index)
	case s.Size < 0:
		return fmt.Errorf("%w: segment size must not be negative, got %d", ErrInvalid, s.Size)
	}
	return nil
}

// MultipartUpload is an in-progress S3 multipart upload. ChunkSize is fixed at
// creation so every part is encoded identically.
type MultipartUpload struct {
	ID        string
	PoolID    string
	ObjectKey string
	AccountID string

	ContentType string

	ChunkSize int64

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (m MultipartUpload) Validate() error {
	switch {
	case m.ID == "":
		return fmt.Errorf("%w: multipart upload id must not be empty", ErrInvalid)
	case m.PoolID == "":
		return fmt.Errorf("%w: multipart upload must belong to a pool", ErrInvalid)
	case m.ObjectKey == "":
		return fmt.Errorf("%w: multipart upload must name an object key", ErrInvalid)
	case m.AccountID == "":
		return fmt.Errorf("%w: multipart upload must belong to an account", ErrInvalid)
	case m.ChunkSize < MinChunkSize:
		return fmt.Errorf("%w: chunk size must be at least %d bytes, got %d",
			ErrInvalid, int64(MinChunkSize), m.ChunkSize)
	case m.ChunkSize > MaxChunkSize:
		return fmt.Errorf("%w: chunk size must be at most %d bytes, got %d",
			ErrInvalid, int64(MaxChunkSize), m.ChunkSize)
	}
	return nil
}

// MultipartPart is one uploaded part of a multipart upload. SHA256 is the
// integrity hash; MD5 feeds the composite ETag.
type MultipartPart struct {
	UploadID   string
	PartNumber int

	Size   int64
	ETag   string
	SHA256 string
	MD5    string

	RemoteID string

	CreatedAt time.Time
}

func (p MultipartPart) Validate() error {
	switch {
	case p.UploadID == "":
		return fmt.Errorf("%w: part must belong to an upload", ErrInvalid)
	case p.PartNumber < 1:
		return fmt.Errorf("%w: part number must be at least 1, got %d", ErrInvalid, p.PartNumber)
	case p.Size < 0:
		return fmt.Errorf("%w: part size must not be negative, got %d", ErrInvalid, p.Size)
	case p.ETag == "":
		return fmt.Errorf("%w: part must record an ETag", ErrInvalid)
	case p.SHA256 == "":
		return fmt.Errorf("%w: part must record a SHA-256", ErrInvalid)
	case p.MD5 == "":
		return fmt.Errorf("%w: part must record an MD5", ErrInvalid)
	case p.RemoteID == "":
		return fmt.Errorf("%w: part must record the remote object id", ErrInvalid)
	}
	return nil
}
