package object

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/config"
	"github.com/VibolSovichea/distributed-drive/internal/db"
	"github.com/VibolSovichea/distributed-drive/internal/db/migrate"
	"github.com/VibolSovichea/distributed-drive/internal/id"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/metadata/sqlite"
)

func newStore(t *testing.T) *sqlite.Store {
	t.Helper()

	cfg := config.DatabaseConfig{
		Path:          filepath.Join(t.TempDir(), "test.db"),
		BusyTimeout:   2 * time.Second,
		MaxOpenConns:  1,
		MigrateOnOpen: true,
	}
	sqlDB, err := db.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("db.Open() error = %v, want nil", err)
	}
	if _, err := migrate.New(sqlDB).Up(t.Context()); err != nil {
		t.Fatalf("migrate.Up() error = %v, want nil", err)
	}

	store := sqlite.New(sqlDB)
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close() error = %v, want nil", err)
		}
	})
	return store
}

func newAccount(t *testing.T, store metadata.Store, name string) metadata.Account {
	t.Helper()

	now := time.Now().UTC()
	account := metadata.Account{ID: id.New(), Name: name, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAccount(t.Context(), account); err != nil {
		t.Fatalf("CreateAccount() error = %v, want nil", err)
	}
	return account
}

func newObject(t *testing.T, store metadata.Store, poolID, key string) metadata.File {
	t.Helper()

	now := time.Now().UTC()
	file := metadata.File{
		ID:           id.New(),
		PoolID:       poolID,
		Name:         key,
		ObjectKey:    key,
		ChunkSize:    DefaultChunkSize,
		DataChunks:   DefaultDataChunks,
		ParityChunks: DefaultParityChunks,
		Status:       metadata.FileStatusPending,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := store.CreateFile(t.Context(), file); err != nil {
		t.Fatalf("CreateFile() error = %v, want nil", err)
	}
	return file
}

func TestCreateListGetAndDelete(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := newAccount(t, store, "team")
	manager := NewManager(store)

	created, err := manager.Create(t.Context(), account.ID, "photos")
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if created.BucketName != "photos" || created.Name != "photos" {
		t.Errorf("created bucket names = %q/%q, want photos", created.BucketName, created.Name)
	}
	if created.AccountID != account.ID {
		t.Errorf("created account = %q, want %q", created.AccountID, account.ID)
	}
	if created.DataChunks != DefaultDataChunks || created.ParityChunks != DefaultParityChunks ||
		created.ChunkSize != DefaultChunkSize || !created.Encrypted {
		t.Errorf("created layout = %+v, want the V1 default", created)
	}

	got, err := manager.Get(t.Context(), account.ID, "photos")
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if got.ID != created.ID {
		t.Errorf("Get() id = %q, want %q", got.ID, created.ID)
	}

	buckets, err := manager.List(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if len(buckets) != 1 || buckets[0].BucketName != "photos" {
		t.Errorf("List() = %+v, want just photos", buckets)
	}

	if err := manager.Delete(t.Context(), account.ID, "photos"); err != nil {
		t.Fatalf("Delete() error = %v, want nil", err)
	}
	if _, err := manager.Get(t.Context(), account.ID, "photos"); !errors.Is(err, ErrNoSuchBucket) {
		t.Errorf("Get() after delete error = %v, want ErrNoSuchBucket", err)
	}
}

func TestBucketsAreScopedToTheirAccount(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	alice := newAccount(t, store, "alice")
	bob := newAccount(t, store, "bob")
	manager := NewManager(store)

	if _, err := manager.Create(t.Context(), alice.ID, "shared"); err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}

	if _, err := manager.Get(t.Context(), bob.ID, "shared"); !errors.Is(err, ErrNoSuchBucket) {
		t.Errorf("Get() by another account error = %v, want ErrNoSuchBucket", err)
	}
	if _, err := manager.Create(t.Context(), bob.ID, "shared"); !errors.Is(err, ErrBucketAlreadyExists) {
		t.Errorf("Create() by another account error = %v, want ErrBucketAlreadyExists", err)
	}
	if err := manager.Delete(t.Context(), bob.ID, "shared"); !errors.Is(err, ErrNoSuchBucket) {
		t.Errorf("Delete() by another account error = %v, want ErrNoSuchBucket", err)
	}

	buckets, err := manager.List(t.Context(), bob.ID)
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if len(buckets) != 0 {
		t.Errorf("List() for bob = %+v, want none", buckets)
	}
}

func TestCreateOwnedAgainIsDistinguished(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := newAccount(t, store, "team")
	manager := NewManager(store)

	if _, err := manager.Create(t.Context(), account.ID, "again"); err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if _, err := manager.Create(t.Context(), account.ID, "again"); !errors.Is(err, ErrBucketAlreadyOwnedByYou) {
		t.Errorf("second Create() error = %v, want ErrBucketAlreadyOwnedByYou", err)
	}
}

func TestDeleteRefusesANonEmptyBucket(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := newAccount(t, store, "team")
	manager := NewManager(store)

	bucket, err := manager.Create(t.Context(), account.ID, "objects")
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	newObject(t, store, bucket.ID, "one.txt")

	if err := manager.Delete(t.Context(), account.ID, "objects"); !errors.Is(err, ErrBucketNotEmpty) {
		t.Errorf("Delete() error = %v, want ErrBucketNotEmpty", err)
	}
}

func TestDeleteMissingBucket(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := newAccount(t, store, "team")
	manager := NewManager(store)

	if err := manager.Delete(t.Context(), account.ID, "missing"); !errors.Is(err, ErrNoSuchBucket) {
		t.Errorf("Delete() error = %v, want ErrNoSuchBucket", err)
	}
}

func TestCustomLayoutIsUsed(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := newAccount(t, store, "team")
	layout := Layout{DataChunks: 2, ParityChunks: 1, ChunkSize: 2 << 20, Encrypted: false}
	manager := NewManager(store, WithLayout(layout))

	created, err := manager.Create(t.Context(), account.ID, "custom")
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if created.DataChunks != 2 || created.ParityChunks != 1 ||
		created.ChunkSize != 2<<20 || created.Encrypted {
		t.Errorf("created layout = %+v, want %+v", created, layout)
	}
}

func TestValidateBucketName(t *testing.T) {
	t.Parallel()

	valid := []string{
		"abc",
		"my-bucket",
		"logs.2026",
		"a1-b2",
		strings.Repeat("a", 63),
	}
	for _, name := range valid {
		if err := ValidateBucketName(name); err != nil {
			t.Errorf("ValidateBucketName(%q) error = %v, want nil", name, err)
		}
	}

	invalid := []string{
		"",
		"ab",
		strings.Repeat("a", 64),
		"Upper",
		"under_score",
		"-start",
		"end-",
		"a..b",
		"a.-b",
		"a-.b",
		"192.168.1.1",
		"xn--punycode",
		"bucket-s3alias",
		"bucket--ol-s3",
		"bucket-s3-accelerate",
	}
	for _, name := range invalid {
		if err := ValidateBucketName(name); !errors.Is(err, ErrInvalidBucketName) {
			t.Errorf("ValidateBucketName(%q) error = %v, want ErrInvalidBucketName", name, err)
		}
	}
}
