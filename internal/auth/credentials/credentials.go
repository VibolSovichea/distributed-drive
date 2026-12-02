// Package credentials issues and resolves S3 access keys. Secrets are stored
// encrypted with AES-256-GCM under a key derived from the operator master key
// (ADR-01); plaintext is cached only in memory.
package credentials

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"golang.org/x/crypto/hkdf"

	ddcrypto "github.com/VibolSovichea/distributed-drive/internal/crypto"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

const (
	// AccessKeyPrefix identifies keys issued by this server.
	AccessKeyPrefix = "DD0"

	// MinMasterKeyLength is the shortest accepted DD_S3_ACCESS_KEY_MASTER.
	MinMasterKeyLength = 32

	accessKeyEntropy = 16
	secretEntropy    = 40

	keyDerivationSalt = "distributed-drive-s3-credential-key-v1"
	keyDerivationInfo = "aes-256-gcm"
)

var (
	ErrWeakMasterKey = errors.New("credentials: the master key must be at least 32 bytes")
	ErrRevoked       = errors.New("credentials: the access key has been revoked")
	ErrDecrypt       = errors.New("credentials: cannot decrypt the stored secret")
)

// DeriveKey turns the operator master secret into a 32-byte AES key.
func DeriveKey(master string) ([]byte, error) {
	if len(master) < MinMasterKeyLength {
		return nil, ErrWeakMasterKey
	}

	reader := hkdf.New(sha256.New, []byte(master), []byte(keyDerivationSalt), []byte(keyDerivationInfo))
	key := make([]byte, ddcrypto.KeySize)
	if _, err := io.ReadFull(reader, key); err != nil {
		return nil, fmt.Errorf("credentials: derive key: %w", err)
	}
	return key, nil
}

// NewAccessKey generates a DD0-prefixed access key from 16 random bytes.
func NewAccessKey() (string, error) {
	return generateAccessKey(rand.Reader)
}

// NewSecret generates a 40-byte base64url secret.
func NewSecret() (string, error) {
	return generateSecret(rand.Reader)
}

// Manager issues and resolves credentials against a metadata store.
type Manager struct {
	store  metadata.Store
	cipher ddcrypto.Cipher
	key    []byte
	now    func() time.Time
	rand   io.Reader

	mu    sync.RWMutex
	cache map[string]string
}

// Option customises a Manager. It exists for tests.
type Option func(*Manager)

func WithClock(now func() time.Time) Option {
	return func(m *Manager) {
		if now != nil {
			m.now = now
		}
	}
}

func WithRandom(reader io.Reader) Option {
	return func(m *Manager) {
		if reader != nil {
			m.rand = reader
		}
	}
}

func WithCipher(cipher ddcrypto.Cipher) Option {
	return func(m *Manager) {
		if cipher != nil {
			m.cipher = cipher
		}
	}
}

// NewManager derives the encryption key and returns a credential manager.
func NewManager(store metadata.Store, masterKey string, opts ...Option) (*Manager, error) {
	if store == nil {
		return nil, errors.New("credentials: a metadata store is required")
	}

	key, err := DeriveKey(masterKey)
	if err != nil {
		return nil, err
	}

	m := &Manager{
		store:  store,
		cipher: ddcrypto.DefaultCipher,
		key:    key,
		now:    time.Now,
		rand:   rand.Reader,
		cache:  make(map[string]string),
	}
	for _, opt := range opts {
		opt(m)
	}
	return m, nil
}

// Create issues a credential for an account and returns the plaintext secret,
// which is the only time it is available.
func (m *Manager) Create(ctx context.Context, accountID string) (metadata.Credential, string, error) {
	secret, err := generateSecret(m.rand)
	if err != nil {
		return metadata.Credential{}, "", err
	}
	secretEnc, secretNonce, err := m.seal(secret)
	if err != nil {
		return metadata.Credential{}, "", err
	}

	var conflict error
	for attempt := 0; attempt < 3; attempt++ {
		accessKey, err := generateAccessKey(m.rand)
		if err != nil {
			return metadata.Credential{}, "", err
		}

		credential := metadata.Credential{
			AccessKey:   accessKey,
			AccountID:   accountID,
			SecretEnc:   secretEnc,
			SecretNonce: secretNonce,
			CreatedAt:   m.now().UTC(),
		}
		if err := m.store.CreateCredential(ctx, credential); err != nil {
			if errors.Is(err, metadata.ErrConflict) {
				conflict = err
				continue
			}
			return metadata.Credential{}, "", err
		}
		return credential, secret, nil
	}
	return metadata.Credential{}, "", conflict
}

// Revoke marks a credential unusable and drops its cached secret.
func (m *Manager) Revoke(ctx context.Context, accessKey string) error {
	if err := m.store.RevokeCredential(ctx, accessKey, m.now().UTC()); err != nil {
		return err
	}
	m.forget(accessKey)
	return nil
}

// Secret resolves the plaintext secret for an access key.
func (m *Manager) Secret(ctx context.Context, accessKey string) (string, error) {
	if secret, ok := m.cached(accessKey); ok {
		return secret, nil
	}

	credential, err := m.store.GetCredential(ctx, accessKey)
	if err != nil {
		return "", err
	}
	if credential.Revoked() {
		return "", ErrRevoked
	}

	secret, err := m.open(credential)
	if err != nil {
		return "", err
	}
	m.remember(accessKey, secret)
	return secret, nil
}

// Lookup adapts Secret to the sigv4 secret lookup contract.
func (m *Manager) Lookup(ctx context.Context, accessKey string) (string, bool) {
	secret, err := m.Secret(ctx, accessKey)
	return secret, err == nil
}

func (m *Manager) seal(secret string) ([]byte, []byte, error) {
	nonce := make([]byte, m.cipher.NonceSize())
	if _, err := io.ReadFull(m.rand, nonce); err != nil {
		return nil, nil, fmt.Errorf("credentials: generate nonce: %w", err)
	}

	encrypted, err := m.cipher.Seal(m.key, []byte(secret), nonce)
	if err != nil {
		return nil, nil, fmt.Errorf("credentials: encrypt secret: %w", err)
	}
	return encrypted, nonce, nil
}

func (m *Manager) open(credential metadata.Credential) (string, error) {
	plaintext, err := m.cipher.Open(m.key, credential.SecretEnc, credential.SecretNonce)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	return string(plaintext), nil
}

func (m *Manager) cached(accessKey string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	secret, ok := m.cache[accessKey]
	return secret, ok
}

func (m *Manager) remember(accessKey, secret string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cache[accessKey] = secret
}

func (m *Manager) forget(accessKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.cache, accessKey)
}

func generateAccessKey(reader io.Reader) (string, error) {
	buf := make([]byte, accessKeyEntropy)
	if _, err := io.ReadFull(reader, buf); err != nil {
		return "", fmt.Errorf("credentials: generate access key: %w", err)
	}
	return AccessKeyPrefix + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

func generateSecret(reader io.Reader) (string, error) {
	buf := make([]byte, secretEntropy)
	if _, err := io.ReadFull(reader, buf); err != nil {
		return "", fmt.Errorf("credentials: generate secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
