// Package object is the bucket-facing service. It reuses the pool persistence
// model but speaks in S3 terms at the boundary: buckets have owners, globally
// unique names, and cannot be deleted while they still hold objects.
package object

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/id"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

const (
	DefaultDataChunks   = 4
	DefaultParityChunks = 2
	DefaultChunkSize    = 1 << 20
)

var (
	ErrInvalidBucketName       = errors.New("object: invalid bucket name")
	ErrNoSuchBucket            = errors.New("object: no such bucket")
	ErrBucketNotEmpty          = errors.New("object: bucket is not empty")
	ErrBucketAlreadyExists     = errors.New("object: bucket already exists")
	ErrBucketAlreadyOwnedByYou = errors.New("object: bucket already owned by this account")
)

// Layout is the erasure-coding layout given to buckets created over S3.
type Layout struct {
	DataChunks   int
	ParityChunks int
	ChunkSize    int64
	Encrypted    bool
}

// DefaultLayout is the V1 bucket default.
func DefaultLayout() Layout {
	return Layout{
		DataChunks:   DefaultDataChunks,
		ParityChunks: DefaultParityChunks,
		ChunkSize:    DefaultChunkSize,
		Encrypted:    true,
	}
}

// Store is the subset of metadata.Store the bucket service needs.
type Store interface {
	CreatePool(ctx context.Context, pool metadata.Pool) error
	GetPoolByBucketName(ctx context.Context, bucketName string) (metadata.Pool, error)
	ListAccountPools(ctx context.Context, accountID string) ([]metadata.Pool, error)
	ListPoolFiles(ctx context.Context, poolID string) ([]metadata.File, error)
	DeletePool(ctx context.Context, id string) error

	WithTx(ctx context.Context, fn func(ctx context.Context, tx metadata.Store) error) error
}

// Service is the bucket operations the S3 listener calls.
type Service interface {
	Create(ctx context.Context, accountID, name string) (metadata.Pool, error)
	Get(ctx context.Context, accountID, name string) (metadata.Pool, error)
	List(ctx context.Context, accountID string) ([]metadata.Pool, error)
	Delete(ctx context.Context, accountID, name string) error
}

var _ Service = (*Manager)(nil)

// Option customises a Manager. It exists for tests.
type Option func(*Manager)

func WithClock(now func() time.Time) Option {
	return func(m *Manager) {
		if now != nil {
			m.now = now
		}
	}
}

func WithLayout(layout Layout) Option {
	return func(m *Manager) {
		m.layout = layout
	}
}

// Manager implements bucket rules over the pool store.
type Manager struct {
	store  Store
	now    func() time.Time
	layout Layout
}

func NewManager(store Store, opts ...Option) *Manager {
	m := &Manager{
		store:  store,
		now:    time.Now,
		layout: DefaultLayout(),
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func (m *Manager) Create(ctx context.Context, accountID, name string) (metadata.Pool, error) {
	if strings.TrimSpace(accountID) == "" {
		return metadata.Pool{}, fmt.Errorf("%w: an account is required", metadata.ErrInvalid)
	}
	if err := ValidateBucketName(name); err != nil {
		return metadata.Pool{}, err
	}

	now := m.now().UTC()
	pool := metadata.Pool{
		ID:           id.New(),
		Name:         name,
		BucketName:   name,
		AccountID:    accountID,
		DataChunks:   m.layout.DataChunks,
		ParityChunks: m.layout.ParityChunks,
		ChunkSize:    m.layout.ChunkSize,
		Encrypted:    m.layout.Encrypted,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := pool.Validate(); err != nil {
		return metadata.Pool{}, err
	}

	if err := m.store.CreatePool(ctx, pool); err != nil {
		if !errors.Is(err, metadata.ErrConflict) {
			return metadata.Pool{}, fmt.Errorf("object: create bucket %q: %w", name, err)
		}

		existing, getErr := m.store.GetPoolByBucketName(ctx, name)
		if getErr == nil && existing.AccountID == accountID {
			return metadata.Pool{}, fmt.Errorf("%w: %s", ErrBucketAlreadyOwnedByYou, name)
		}
		return metadata.Pool{}, fmt.Errorf("%w: %s", ErrBucketAlreadyExists, name)
	}

	return pool, nil
}

func (m *Manager) Get(ctx context.Context, accountID, name string) (metadata.Pool, error) {
	pool, err := m.store.GetPoolByBucketName(ctx, name)
	if errors.Is(err, metadata.ErrNotFound) {
		return metadata.Pool{}, fmt.Errorf("%w: %s", ErrNoSuchBucket, name)
	}
	if err != nil {
		return metadata.Pool{}, fmt.Errorf("object: get bucket %q: %w", name, err)
	}
	if pool.AccountID != accountID || pool.BucketName == "" {
		return metadata.Pool{}, fmt.Errorf("%w: %s", ErrNoSuchBucket, name)
	}
	return pool, nil
}

func (m *Manager) List(ctx context.Context, accountID string) ([]metadata.Pool, error) {
	pools, err := m.store.ListAccountPools(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("object: list buckets: %w", err)
	}

	buckets := make([]metadata.Pool, 0, len(pools))
	for _, pool := range pools {
		if pool.BucketName != "" {
			buckets = append(buckets, pool)
		}
	}
	return buckets, nil
}

func (m *Manager) Delete(ctx context.Context, accountID, name string) error {
	return m.store.WithTx(ctx, func(ctx context.Context, tx metadata.Store) error {
		pool, err := tx.GetPoolByBucketName(ctx, name)
		if errors.Is(err, metadata.ErrNotFound) {
			return fmt.Errorf("%w: %s", ErrNoSuchBucket, name)
		}
		if err != nil {
			return fmt.Errorf("object: get bucket %q: %w", name, err)
		}
		if pool.AccountID != accountID || pool.BucketName == "" {
			return fmt.Errorf("%w: %s", ErrNoSuchBucket, name)
		}

		files, err := tx.ListPoolFiles(ctx, pool.ID)
		if err != nil {
			return fmt.Errorf("object: list objects in %q: %w", name, err)
		}
		if len(files) > 0 {
			return fmt.Errorf("%w: %s holds %d object(s)", ErrBucketNotEmpty, name, len(files))
		}

		if err := tx.DeletePool(ctx, pool.ID); err != nil {
			if errors.Is(err, metadata.ErrNotFound) {
				return fmt.Errorf("%w: %s", ErrNoSuchBucket, name)
			}
			return fmt.Errorf("object: delete bucket %q: %w", name, err)
		}
		return nil
	})
}

// ValidateBucketName applies the DNS-compatible S3 rules even though the
// service is path-style, because client libraries validate locally too.
func ValidateBucketName(name string) error {
	switch {
	case len(name) < 3:
		return fmt.Errorf("%w: %q is shorter than 3 characters", ErrInvalidBucketName, name)
	case len(name) > 63:
		return fmt.Errorf("%w: %q is longer than 63 characters", ErrInvalidBucketName, name)
	case !isAlnum(name[0]) || !isAlnum(name[len(name)-1]):
		return fmt.Errorf("%w: %q must start and end with a letter or digit", ErrInvalidBucketName, name)
	}

	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-', c == '.':
		default:
			return fmt.Errorf("%w: %q contains %q", ErrInvalidBucketName, name, c)
		}
	}

	for _, bad := range []string{"..", ".-", "-."} {
		if strings.Contains(name, bad) {
			return fmt.Errorf("%w: %q contains %q", ErrInvalidBucketName, name, bad)
		}
	}

	if strings.HasPrefix(name, "xn--") {
		return fmt.Errorf("%w: %q looks like a punycode label", ErrInvalidBucketName, name)
	}
	for _, suffix := range []string{"-s3alias", "--ol-s3", "-s3-accelerate"} {
		if strings.HasSuffix(name, suffix) {
			return fmt.Errorf("%w: %q uses the reserved suffix %q", ErrInvalidBucketName, name, suffix)
		}
	}

	if isIPAddress(name) {
		return fmt.Errorf("%w: %q looks like an IP address", ErrInvalidBucketName, name)
	}

	return nil
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func isIPAddress(name string) bool {
	ip := net.ParseIP(name)
	return ip != nil
}
