package factory

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/node"
	"github.com/VibolSovichea/distributed-drive/internal/provider"
)

const nodeID = "01HQ000000000000000000001"

func newFactory(t *testing.T, mutate func(*Options)) *Factory {
	t.Helper()

	dir := t.TempDir()
	opts := Options{
		GoogleClientID:     "client-id",
		GoogleClientSecret: "client-secret",
		TokenKey:           TokenKeyFromSecret("a test key"),
		TokenDir:           filepath.Join(dir, "tokens"),
		LocalRoot:          filepath.Join(dir, "nodes"),
	}
	if mutate != nil {
		mutate(&opts)
	}

	f, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return f
}

func TestOpenLocalFSCreatesTheNodeDirectory(t *testing.T) {
	t.Parallel()

	f := newFactory(t, nil)

	record := metadata.Node{
		ID:       nodeID,
		Name:     "local-1",
		Provider: metadata.ProviderLocalFS,
		Status:   metadata.NodeStatusHealthy,
	}

	client, err := f.Open(context.Background(), record)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	want := filepath.Join(f.opts.LocalRoot, nodeID)
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("the node directory %s was not created: %v", want, err)
	}

	if _, err := client.Upload(context.Background(),
		strings.NewReader("data"), provider.ObjectMetadata{Name: "shard", Size: 4}); err != nil {
		t.Errorf("Upload through the local node: %v", err)
	}
}

func TestOpenLocalFSRefusesWithoutARoot(t *testing.T) {
	t.Parallel()

	f := newFactory(t, func(o *Options) { o.LocalRoot = "" })

	_, err := f.Open(context.Background(), metadata.Node{
		ID: nodeID, Name: "l", Provider: metadata.ProviderLocalFS,
	})
	if !errors.Is(err, node.ErrNoClient) {
		t.Errorf("error = %v, want ErrNoClient", err)
	}
}

func TestOpenRejectsAnUnknownProvider(t *testing.T) {
	t.Parallel()

	f := newFactory(t, nil)

	_, err := f.Open(context.Background(), metadata.Node{
		ID: nodeID, Name: "x", Provider: metadata.Provider("dropbox"),
	})
	if !errors.Is(err, node.ErrNoClient) {
		t.Errorf("error = %v, want ErrNoClient", err)
	}
}

func TestNodeIDMustBeAUsablePathSegment(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", ".", "..", "a/b", `a\b`, "..\\.."} {
		if err := validateIDSegment(id); err == nil {
			t.Errorf("validateIDSegment(%q) accepted it", id)
		}
	}

	if err := validateIDSegment(nodeID); err != nil {
		t.Errorf("validateIDSegment(%q) = %v, want it accepted", nodeID, err)
	}
}

func TestStateIsSignedAndCarriesTheNode(t *testing.T) {
	t.Parallel()

	f := newFactory(t, nil)

	state, err := f.NewState(nodeID)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	got, err := f.nodeIDFromState(state)
	if err != nil {
		t.Fatalf("nodeIDFromState: %v", err)
	}
	if got != nodeID {
		t.Errorf("node = %q, want %q", got, nodeID)
	}
}

func TestStateCannotBeEditedToNameAnotherNode(t *testing.T) {
	t.Parallel()

	f := newFactory(t, nil)

	state, err := f.NewState(nodeID)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	raw, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil {
		t.Fatalf("decode the state: %v", err)
	}
	forged := make([]byte, len(raw))
	copy(forged, raw)
	copy(forged[len(statePrefix):], []byte("01HQ000000000000000000002"))

	if _, err := f.nodeIDFromState(base64.RawURLEncoding.EncodeToString(forged)); err == nil {
		t.Fatal("an edited state must not verify")
	}
}

func TestStateFromAnotherKeyDoesNotVerify(t *testing.T) {
	t.Parallel()

	minted := newFactory(t, nil)
	other := newFactory(t, func(o *Options) {
		o.TokenKey = TokenKeyFromSecret("a completely different key")
	})

	state, err := minted.NewState(nodeID)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	if _, err := other.nodeIDFromState(state); err == nil {
		t.Error("a state signed with another key must not verify")
	}
}
