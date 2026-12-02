package credentials

import (
	"bytes"
	"encoding/base32"
	"encoding/base64"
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

var testTime = time.Date(2026, 3, 14, 15, 9, 26, 0, time.UTC)

func newStore(t *testing.T) metadata.Store {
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

func mustAccount(t *testing.T, store metadata.Store, name string) metadata.Account {
	t.Helper()

	account := metadata.Account{
		ID:        id.New(),
		Name:      name,
		CreatedAt: testTime,
		UpdatedAt: testTime,
	}
	if err := store.CreateAccount(t.Context(), account); err != nil {
		t.Fatalf("CreateAccount() error = %v, want nil", err)
	}
	return account
}

func mustManager(t *testing.T, store metadata.Store, master string) *Manager {
	t.Helper()

	m, err := NewManager(store, master)
	if err != nil {
		t.Fatalf("NewManager() error = %v, want nil", err)
	}
	return m
}

func masterKey() string {
	return strings.Repeat("k", MinMasterKeyLength)
}

func TestDeriveKeyIsDeterministicAndDistinct(t *testing.T) {
	t.Parallel()

	a, err := DeriveKey(masterKey())
	if err != nil {
		t.Fatalf("DeriveKey() error = %v, want nil", err)
	}
	b, err := DeriveKey(masterKey())
	if err != nil {
		t.Fatalf("DeriveKey() error = %v, want nil", err)
	}
	if !bytes.Equal(a, b) {
		t.Error("the same master key must derive the same encryption key")
	}
	if len(a) != 32 {
		t.Errorf("key length = %d, want 32", len(a))
	}

	c, err := DeriveKey(masterKey() + "x")
	if err != nil {
		t.Fatalf("DeriveKey() error = %v, want nil", err)
	}
	if bytes.Equal(a, c) {
		t.Error("different master keys must derive different encryption keys")
	}
}

func TestDeriveKeyRejectsWeakMaster(t *testing.T) {
	t.Parallel()

	if _, err := DeriveKey(strings.Repeat("k", MinMasterKeyLength-1)); !errors.Is(err, ErrWeakMasterKey) {
		t.Errorf("DeriveKey(short) error = %v, want ErrWeakMasterKey", err)
	}
}

func TestGeneratedKeyFormats(t *testing.T) {
	t.Parallel()

	accessKey, err := NewAccessKey()
	if err != nil {
		t.Fatalf("NewAccessKey() error = %v, want nil", err)
	}
	if !strings.HasPrefix(accessKey, AccessKeyPrefix) {
		t.Errorf("access key %q does not start with %q", accessKey, AccessKeyPrefix)
	}
	rawKey, err := base32.StdEncoding.WithPadding(base32.NoPadding).
		DecodeString(strings.TrimPrefix(accessKey, AccessKeyPrefix))
	if err != nil {
		t.Fatalf("access key is not base32: %v", err)
	}
	if len(rawKey) != accessKeyEntropy {
		t.Errorf("access key entropy = %d bytes, want %d", len(rawKey), accessKeyEntropy)
	}

	secret, err := NewSecret()
	if err != nil {
		t.Fatalf("NewSecret() error = %v, want nil", err)
	}
	rawSecret, err := base64.RawURLEncoding.DecodeString(secret)
	if err != nil {
		t.Fatalf("secret is not base64url: %v", err)
	}
	if len(rawSecret) != secretEntropy {
		t.Errorf("secret entropy = %d bytes, want %d", len(rawSecret), secretEntropy)
	}

	seen := make(map[string]bool)
	for i := 0; i < 50; i++ {
		key, err := NewAccessKey()
		if err != nil {
			t.Fatalf("NewAccessKey() error = %v, want nil", err)
		}
		if seen[key] {
			t.Fatalf("NewAccessKey() repeated %q", key)
		}
		seen[key] = true
	}
}

func TestCreateStoresOnlyEncryptedSecrets(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := mustAccount(t, store, "team")
	m := mustManager(t, store, masterKey())

	credential, secret, err := m.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if secret == "" {
		t.Fatal("Create() returned an empty secret")
	}
	if bytes.Contains(credential.SecretEnc, []byte(secret)) {
		t.Fatal("the ciphertext contains the plaintext secret")
	}
	if len(credential.SecretNonce) == 0 {
		t.Fatal("the credential has no nonce")
	}

	stored, err := store.GetCredential(t.Context(), credential.AccessKey)
	if err != nil {
		t.Fatalf("GetCredential() error = %v, want nil", err)
	}
	if bytes.Contains(stored.SecretEnc, []byte(secret)) {
		t.Fatal("the stored ciphertext contains the plaintext secret")
	}

	got, err := m.Secret(t.Context(), credential.AccessKey)
	if err != nil {
		t.Fatalf("Secret() error = %v, want nil", err)
	}
	if got != secret {
		t.Errorf("Secret() = %q, want the issued secret", got)
	}
}

func TestEachCredentialUsesAFreshNonce(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := mustAccount(t, store, "team")
	m := mustManager(t, store, masterKey())

	first, _, err := m.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	second, _, err := m.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if bytes.Equal(first.SecretNonce, second.SecretNonce) {
		t.Error("two credentials share a nonce")
	}
}

func TestRevokeInvalidatesTheCache(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := mustAccount(t, store, "team")
	m := mustManager(t, store, masterKey())

	credential, _, err := m.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if _, err := m.Secret(t.Context(), credential.AccessKey); err != nil {
		t.Fatalf("Secret() error = %v, want nil", err)
	}

	if err := m.Revoke(t.Context(), credential.AccessKey); err != nil {
		t.Fatalf("Revoke() error = %v, want nil", err)
	}

	if _, err := m.Secret(t.Context(), credential.AccessKey); !errors.Is(err, ErrRevoked) {
		t.Errorf("Secret() after revoke error = %v, want ErrRevoked", err)
	}
	if _, ok := m.Lookup(t.Context(), credential.AccessKey); ok {
		t.Error("Lookup() = true after revoke, want false")
	}
}

func TestSecretRejectsAnotherMasterKey(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := mustAccount(t, store, "team")
	issuer := mustManager(t, store, masterKey())

	credential, _, err := issuer.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}

	other := mustManager(t, store, masterKey()+"different")
	if _, err := other.Secret(t.Context(), credential.AccessKey); !errors.Is(err, ErrDecrypt) {
		t.Errorf("Secret() with another master error = %v, want ErrDecrypt", err)
	}
}

func TestCreateRequiresAnAccount(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	m := mustManager(t, store, masterKey())

	if _, _, err := m.Create(t.Context(), id.New()); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("Create() error = %v, want metadata.ErrNotFound", err)
	}
}

func TestCreateReportsEntropyFailures(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	m, err := NewManager(store, masterKey(), WithRandom(failingReader{}))
	if err != nil {
		t.Fatalf("NewManager() error = %v, want nil", err)
	}

	if _, _, err := m.Create(t.Context(), "account"); err == nil {
		t.Fatal("Create() error = nil, want a random source failure")
	}
}

func TestCreateUsesTheClock(t *testing.T) {
	t.Parallel()

	store := newStore(t)
	account := mustAccount(t, store, "team")
	m, err := NewManager(store, masterKey(), WithClock(func() time.Time { return testTime }))
	if err != nil {
		t.Fatalf("NewManager() error = %v, want nil", err)
	}

	credential, _, err := m.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	if !credential.CreatedAt.Equal(testTime) {
		t.Errorf("CreatedAt = %v, want %v", credential.CreatedAt, testTime)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("no entropy")
}
