package factory

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/node"
	"github.com/VibolSovichea/distributed-drive/internal/provider"
	"github.com/VibolSovichea/distributed-drive/internal/provider/localfs"
)

type Options struct {
	GoogleClientID     string
	GoogleClientSecret string

	GoogleRedirectURI string

	TokenKey []byte

	TokenDir string

	LocalRoot string

	Logger *slog.Logger
}

type Factory struct {
	opts Options

	mu         sync.Mutex
	localRoots map[string]string

	stateKey []byte

	// drive holds the Google Drive state. It is empty unless the gdrive build
	// tag is set (ADR-09).
	drive
}

var _ node.Factory = (*Factory)(nil)

func New(opts Options) (*Factory, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}

	return &Factory{
		opts:       opts,
		localRoots: make(map[string]string),
		stateKey:   opts.TokenKey,
		drive:      newDrive(),
	}, nil
}

func (f *Factory) Open(ctx context.Context, n metadata.Node) (provider.StorageNode, error) {
	switch n.Provider {
	case metadata.ProviderGoogleDrive:
		return f.openDrive(ctx, n)
	case metadata.ProviderLocalFS:
		return f.openLocalFS(n)
	default:
		return nil, fmt.Errorf("%w: no client for provider %q", node.ErrNoClient, n.Provider)
	}
}

// TokenKeyFromSecret derives the 32-byte token encryption key from an operator
// supplied secret. It stays in the shared factory so the app does not need to
// import the gdrive package in the default build.
func TokenKeyFromSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func (f *Factory) NewState(nodeID string) (string, error) {
	if err := validateIDSegment(nodeID); err != nil {
		return "", err
	}
	if len(f.stateKey) == 0 {
		return "", fmt.Errorf("%w: no token encryption key is configured, "+
			"so an authorisation state cannot be signed", node.ErrNoClient)
	}

	body := statePrefix + nodeID
	mac := computeStateMAC(f.stateKey, body)

	return base64.RawURLEncoding.EncodeToString(append([]byte(body), mac[:stateMACLen]...)), nil
}

func (f *Factory) NodeOf(state string) (string, bool) {
	nodeID, err := f.nodeIDFromState(state)
	if err != nil {
		return "", false
	}
	return nodeID, true
}

func (f *Factory) nodeIDFromState(state string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil {
		return "", fmt.Errorf("%w: the authorisation state is not readable", node.ErrNoClient)
	}

	if len(raw) <= len(statePrefix)+stateMACLen || string(raw[:len(statePrefix)]) != statePrefix {
		return "", fmt.Errorf("%w: the authorisation state is malformed", node.ErrNoClient)
	}

	nodeID := string(raw[len(statePrefix) : len(raw)-stateMACLen])
	got := raw[len(raw)-stateMACLen:]

	want := computeStateMAC(f.stateKey, statePrefix+nodeID)
	if subtle.ConstantTimeCompare(want[:stateMACLen], got) != 1 {

		return "", fmt.Errorf("%w: the authorisation state does not verify", node.ErrNoClient)
	}

	return nodeID, nil
}

const (
	statePrefix = "v1"
	stateMACLen = 16
)

func computeStateMAC(key []byte, body string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("authflow-state-v1"))
	mac.Write([]byte(body))
	return mac.Sum(nil)
}

func (f *Factory) openLocalFS(n metadata.Node) (provider.StorageNode, error) {
	root, err := f.localRoot(n)
	if err != nil {
		return nil, err
	}

	client, err := localfs.New(localfs.Config{Root: root, AccountID: n.ID})
	if err != nil {
		return nil, fmt.Errorf("%w: open a local node: %w", node.ErrNoClient, err)
	}

	return client, nil
}

func (f *Factory) localRoot(n metadata.Node) (string, error) {
	if strings.TrimSpace(f.opts.LocalRoot) == "" {
		return "", fmt.Errorf("%w: no local node root is configured", node.ErrNoClient)
	}
	if err := validateIDSegment(n.ID); err != nil {
		return "", err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if root, ok := f.localRoots[n.ID]; ok {
		return root, nil
	}

	root := filepath.Join(f.opts.LocalRoot, n.ID)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("%w: create the node directory: %w", node.ErrNoClient, err)
	}

	f.localRoots[n.ID] = root
	return root, nil
}

func validateIDSegment(id string) error {
	if id == "" {
		return fmt.Errorf("%w: the node id is empty", node.ErrNoClient)
	}
	if strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return fmt.Errorf("%w: node id %q is not a usable path segment", node.ErrNoClient, id)
	}
	return nil
}
