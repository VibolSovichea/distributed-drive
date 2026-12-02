package adm

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/auth/credentials"
	"github.com/VibolSovichea/distributed-drive/internal/config"
	"github.com/VibolSovichea/distributed-drive/internal/db"
	"github.com/VibolSovichea/distributed-drive/internal/db/migrate"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/metadata/sqlite"
)

func newHarness(t *testing.T) (Options, *credentials.Manager) {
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

	manager, err := credentials.NewManager(store, strings.Repeat("k", credentials.MinMasterKeyLength))
	if err != nil {
		t.Fatalf("credentials.NewManager() error = %v, want nil", err)
	}

	return Options{Store: store, Credentials: manager, Out: &bytes.Buffer{}}, manager
}

func value(t *testing.T, out, key string) string {
	t.Helper()

	for _, line := range strings.Split(out, "\n") {
		name, val, ok := strings.Cut(line, "=")
		if ok && name == key {
			return val
		}
	}
	t.Fatalf("output %q has no %q line", out, key)
	return ""
}

func TestCreateAccountThenKeyThenRevoke(t *testing.T) {
	t.Parallel()

	opts, manager := newHarness(t)
	out := opts.Out.(*bytes.Buffer)

	if err := Run(t.Context(), opts, []string{"create-account", "team"}); err != nil {
		t.Fatalf("Run(create-account) error = %v, want nil", err)
	}
	accountID := value(t, out.String(), "account_id")
	if accountID == "" {
		t.Fatal("create-account printed an empty id")
	}

	account, err := opts.Store.GetAccount(t.Context(), accountID)
	if err != nil {
		t.Fatalf("GetAccount() error = %v, want nil", err)
	}
	if account.Name != "team" {
		t.Errorf("account name = %q, want %q", account.Name, "team")
	}

	out.Reset()
	if err := Run(t.Context(), opts, []string{"create-key", accountID}); err != nil {
		t.Fatalf("Run(create-key) error = %v, want nil", err)
	}
	accessKey := value(t, out.String(), "access_key")
	secretKey := value(t, out.String(), "secret_key")
	if !strings.HasPrefix(accessKey, credentials.AccessKeyPrefix) {
		t.Errorf("access key = %q, want the %q prefix", accessKey, credentials.AccessKeyPrefix)
	}
	if got, err := manager.Secret(t.Context(), accessKey); err != nil || got != secretKey {
		t.Fatalf("Secret() = (%q, %v), want the printed secret", got, err)
	}

	out.Reset()
	if err := Run(t.Context(), opts, []string{"revoke-key", accessKey}); err != nil {
		t.Fatalf("Run(revoke-key) error = %v, want nil", err)
	}
	if got := value(t, out.String(), "revoked"); got != accessKey {
		t.Errorf("revoked = %q, want %q", got, accessKey)
	}
	if _, err := manager.Secret(t.Context(), accessKey); !errors.Is(err, credentials.ErrRevoked) {
		t.Errorf("Secret() after revoke error = %v, want ErrRevoked", err)
	}
}

func TestCreateKeyRequiresAnExistingAccount(t *testing.T) {
	t.Parallel()

	opts, _ := newHarness(t)

	err := Run(t.Context(), opts, []string{"create-key", "missing"})
	if !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("Run(create-key) error = %v, want metadata.ErrNotFound", err)
	}
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()

	opts, _ := newHarness(t)

	tests := [][]string{
		nil,
		{"unknown"},
		{"create-account"},
		{"create-account", "a", "b"},
		{"create-key"},
		{"revoke-key"},
	}
	for _, args := range tests {
		if err := Run(t.Context(), opts, args); !errors.Is(err, ErrUsage) {
			t.Errorf("Run(%v) error = %v, want ErrUsage", args, err)
		}
	}
}

func TestHelpWritesUsage(t *testing.T) {
	t.Parallel()

	opts, _ := newHarness(t)
	if err := Run(t.Context(), opts, []string{"help"}); err != nil {
		t.Fatalf("Run(help) error = %v, want nil", err)
	}
	if got := opts.Out.(*bytes.Buffer).String(); !strings.Contains(got, "create-key") {
		t.Errorf("help output = %q, want it to mention create-key", got)
	}
}
