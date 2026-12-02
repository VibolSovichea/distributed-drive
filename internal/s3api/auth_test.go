package s3api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/auth/credentials"
	"github.com/VibolSovichea/distributed-drive/internal/config"
	"github.com/VibolSovichea/distributed-drive/internal/db"
	"github.com/VibolSovichea/distributed-drive/internal/db/migrate"
	"github.com/VibolSovichea/distributed-drive/internal/id"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/metadata/sqlite"
	"github.com/VibolSovichea/distributed-drive/internal/sigv4"
)

var authTime = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func newAuthHarness(t *testing.T) (*SigV4Authenticator, *credentials.Manager, metadata.Account, metadata.Credential, string) {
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

	now := time.Now().UTC()
	account := metadata.Account{ID: id.New(), Name: "team", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateAccount(t.Context(), account); err != nil {
		t.Fatalf("CreateAccount() error = %v, want nil", err)
	}

	manager, err := credentials.NewManager(store, strings.Repeat("k", credentials.MinMasterKeyLength))
	if err != nil {
		t.Fatalf("credentials.NewManager() error = %v, want nil", err)
	}
	credential, secret, err := manager.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}

	auth := NewSigV4Authenticator(manager, store, "us-east-1", func() time.Time { return authTime })
	return auth, manager, account, credential, secret
}

func signedRequest(t *testing.T, method, target, accessKey, secret, region string, signedAt time.Time) *http.Request {
	t.Helper()

	req := httptest.NewRequest(method, target, nil)
	timestamp := signedAt.Format("20060102T150405Z")
	req.Header.Set("X-Amz-Date", timestamp)
	req.Header.Set("X-Amz-Content-Sha256", sigv4.EmptyPayloadHash)

	signed := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	headers := make(map[string][]string, len(req.Header)+1)
	for name, values := range req.Header {
		headers[name] = values
	}
	headers["Host"] = []string{req.Host}

	canonical, err := sigv4.BuildCanonicalRequest(
		req.Method, req.URL.EscapedPath(), req.URL.RawQuery,
		headers, signed, sigv4.EmptyPayloadHash,
	)
	if err != nil {
		t.Fatalf("BuildCanonicalRequest() error = %v", err)
	}

	scope := sigv4.Scope{Date: signedAt.Format("20060102"), Region: region, Service: sigv4.ServiceS3}
	signature := sigv4.Sign(secret, timestamp, scope, canonical)
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope.String(), strings.Join(signed, ";"), signature,
	))

	return req
}

func TestSigV4AuthenticatorAcceptsASignedRequest(t *testing.T) {
	t.Parallel()

	auth, _, account, credential, secret := newAuthHarness(t)
	req := signedRequest(t, http.MethodGet, "http://example.com/", credential.AccessKey, secret, "us-east-1", authTime)

	principal, err := auth.Authenticate(t.Context(), req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v, want nil", err)
	}
	if principal.AccountID != account.ID {
		t.Errorf("account = %q, want %q", principal.AccountID, account.ID)
	}
	if principal.AccessKeyID != credential.AccessKey {
		t.Errorf("access key = %q, want %q", principal.AccessKeyID, credential.AccessKey)
	}
}

func TestSigV4AuthenticatorRejectsTampering(t *testing.T) {
	t.Parallel()

	auth, _, _, credential, secret := newAuthHarness(t)
	req := signedRequest(t, http.MethodGet, "http://example.com/", credential.AccessKey, secret, "us-east-1", authTime)

	authorization := req.Header.Get("Authorization")
	req.Header.Set("Authorization", authorization[:len(authorization)-1]+"0")

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrSignatureMismatch) {
		t.Errorf("Authenticate() error = %v, want ErrSignatureMismatch", err)
	}
}

func TestSigV4AuthenticatorRejectsATamperedPath(t *testing.T) {
	t.Parallel()

	auth, _, _, credential, secret := newAuthHarness(t)
	req := signedRequest(t, http.MethodGet, "http://example.com/photos", credential.AccessKey, secret, "us-east-1", authTime)

	req.URL.Path = "/other"

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrSignatureMismatch) {
		t.Errorf("Authenticate() error = %v, want ErrSignatureMismatch", err)
	}
}

func TestSigV4AuthenticatorRejectsTheWrongRegion(t *testing.T) {
	t.Parallel()

	auth, _, _, credential, secret := newAuthHarness(t)
	req := signedRequest(t, http.MethodGet, "http://example.com/", credential.AccessKey, secret, "eu-west-1", authTime)

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrRegionMismatch) {
		t.Errorf("Authenticate() error = %v, want ErrRegionMismatch", err)
	}
}

func TestSigV4AuthenticatorRejectsClockSkew(t *testing.T) {
	t.Parallel()

	auth, _, _, credential, secret := newAuthHarness(t)
	req := signedRequest(t, http.MethodGet, "http://example.com/", credential.AccessKey, secret, "us-east-1", authTime.Add(10*time.Minute))

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrClockSkew) {
		t.Errorf("Authenticate() error = %v, want ErrClockSkew", err)
	}
}

func TestSigV4AuthenticatorRejectsAnUnknownKey(t *testing.T) {
	t.Parallel()

	auth, _, _, _, secret := newAuthHarness(t)
	req := signedRequest(t, http.MethodGet, "http://example.com/", "DD0UNKNOWN", secret, "us-east-1", authTime)

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrUnknownAccessKey) {
		t.Errorf("Authenticate() error = %v, want ErrUnknownAccessKey", err)
	}
}

func TestSigV4AuthenticatorRejectsARevokedKey(t *testing.T) {
	t.Parallel()

	auth, manager, _, credential, secret := newAuthHarness(t)

	req := signedRequest(t, http.MethodGet, "http://example.com/", credential.AccessKey, secret, "us-east-1", authTime)
	if _, err := auth.Authenticate(t.Context(), req); err != nil {
		t.Fatalf("Authenticate() before revoke error = %v, want nil", err)
	}

	if err := manager.Revoke(t.Context(), credential.AccessKey); err != nil {
		t.Fatalf("Revoke() error = %v, want nil", err)
	}

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrUnknownAccessKey) {
		t.Errorf("Authenticate() after revoke error = %v, want ErrUnknownAccessKey", err)
	}
}

func TestSigV4AuthenticatorRequiresAuthorization(t *testing.T) {
	t.Parallel()

	auth, _, _, _, _ := newAuthHarness(t)
	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)

	if _, err := auth.Authenticate(t.Context(), req); !errors.Is(err, sigv4.ErrMissingAuthorization) {
		t.Errorf("Authenticate() error = %v, want ErrMissingAuthorization", err)
	}
}
