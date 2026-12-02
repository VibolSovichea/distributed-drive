package store

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/crypto"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

func TestUploadAcceptsASourceWithoutAKnownSize(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	body := pattern(3*smallChunk+17, 7)

	file, err := h.store.Upload(t.Context(), UploadInput{
		PoolID: h.pool.ID,
		Name:   "unknown.bin",
		Source: bytes.NewReader(body),
	})
	if err != nil {
		t.Fatalf("Upload() = %v", err)
	}
	if file.Size != int64(len(body)) {
		t.Errorf("file.Size = %d, want %d", file.Size, len(body))
	}

	got, err := h.download(t, file.ID)
	if err != nil {
		t.Fatalf("Download() = %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Errorf("read back %d bytes, want the original %d", len(got), len(body))
	}
	if live := h.liveObjects(); live == 0 {
		t.Error("an unknown-size upload stored no shards")
	}
}

func TestSmallObjectsAreInlined(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	h.store.inlineThreshold = 64 << 10

	body := pattern(1024, 3)
	file := h.upload(t, "small.bin", body)

	if chunks := h.chunks(t, file.ID); len(chunks) != 0 {
		t.Errorf("an inline object has %d shard rows, want 0", len(chunks))
	}
	if live := h.liveObjects(); live != 0 {
		t.Errorf("an inline object stored %d remote shards, want 0", live)
	}
	blob, err := h.meta.GetFileBlob(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFileBlob() = %v", err)
	}
	if !bytes.Equal(blob, body) {
		t.Errorf("blob = %d bytes, want the %d-byte object", len(blob), len(body))
	}

	got, err := h.download(t, file.ID)
	if err != nil {
		t.Fatalf("Download() = %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Error("the inline object did not round trip")
	}
}

func TestInlineThresholdIsExclusive(t *testing.T) {
	t.Parallel()

	const threshold = 64 << 10

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	h.store.inlineThreshold = threshold

	below := h.upload(t, "below.bin", pattern(threshold-1, 4))
	if chunks := h.chunks(t, below.ID); len(chunks) != 0 {
		t.Errorf("an object below the threshold has %d shard rows, want 0", len(chunks))
	}

	at := h.upload(t, "at.bin", pattern(threshold, 5))
	if chunks := h.chunks(t, at.ID); len(chunks) != 4 {
		t.Errorf("an object at the threshold has %d shard rows, want 4", len(chunks))
	}
	if _, err := h.meta.GetFileBlob(t.Context(), at.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("GetFileBlob() for a sharded object = %v, want metadata.ErrNotFound", err)
	}
}

func TestAnUnknownSizeSmallObjectIsInlined(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	h.store.inlineThreshold = 64 << 10

	body := pattern(100, 6)
	file, err := h.store.Upload(t.Context(), UploadInput{
		PoolID: h.pool.ID,
		Name:   "unknown-small.bin",
		Source: bytes.NewReader(body),
	})
	if err != nil {
		t.Fatalf("Upload() = %v", err)
	}
	if chunks := h.chunks(t, file.ID); len(chunks) != 0 {
		t.Errorf("the inline object has %d shard rows, want 0", len(chunks))
	}

	got, err := h.download(t, file.ID)
	if err != nil {
		t.Fatalf("Download() = %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Error("the unknown-size inline object did not round trip")
	}
}

func TestAnEncryptedSmallObjectIsEncryptedInline(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	key := bytes.Repeat([]byte{0x5a}, crypto.KeySize)
	h.store.cipher = crypto.NewCipherConfig(key)
	h.store.inlineThreshold = 64 << 10

	h.pool.Encrypted = true
	if err := h.meta.UpdatePool(t.Context(), h.pool); err != nil {
		t.Fatalf("UpdatePool() = %v", err)
	}

	body := pattern(1024, 7)
	file := h.upload(t, "secret.bin", body)
	if !file.Encrypted {
		t.Fatal("file.Encrypted = false, want true for an encrypted pool")
	}

	blob, err := h.meta.GetFileBlob(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFileBlob() = %v", err)
	}
	if bytes.Equal(blob, body) {
		t.Error("the inline blob is plaintext, want ciphertext")
	}
	if want := len(body) + crypto.DefaultCipher.Overhead(); len(blob) != want {
		t.Errorf("blob length = %d, want %d", len(blob), want)
	}

	got, err := h.download(t, file.ID)
	if err != nil {
		t.Fatalf("Download() = %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Error("the encrypted inline object did not round trip")
	}
}

func TestAnOpaqueObjectKeyIsKeptAsBytes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	key := strings.Repeat("k/", metadata.MaxObjectKeyLength/2)

	file, err := h.store.Upload(t.Context(), UploadInput{
		PoolID:    h.pool.ID,
		Name:      "object",
		ObjectKey: key,
		Source:    bytes.NewReader([]byte("data")),
	})
	if err != nil {
		t.Fatalf("Upload() = %v", err)
	}
	if file.ObjectKey != key {
		t.Errorf("ObjectKey = %q, want it unchanged", file.ObjectKey)
	}

	got, err := h.download(t, file.ID)
	if err != nil {
		t.Fatalf("Download() = %v", err)
	}
	if string(got) != "data" {
		t.Errorf("Download() = %q, want %q", got, "data")
	}

	_, err = h.store.Upload(t.Context(), UploadInput{
		PoolID:    h.pool.ID,
		Name:      "too-long",
		ObjectKey: strings.Repeat("k", metadata.MaxObjectKeyLength+1),
		Source:    bytes.NewReader([]byte("data")),
	})
	if !errors.Is(err, metadata.ErrInvalid) {
		t.Errorf("Upload() with a long key = %v, want metadata.ErrInvalid", err)
	}
}

func TestDeleteFileRemovesShardsAndMetadataIdempotently(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	file := h.upload(t, "delete.bin", pattern(5*smallChunk+7, 8))

	if live := h.liveObjects(); live == 0 {
		t.Fatal("the upload stored no shards")
	}
	if err := h.store.DeleteFile(t.Context(), file.ID); err != nil {
		t.Fatalf("DeleteFile() = %v", err)
	}
	if _, err := h.meta.GetFile(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("GetFile() after delete = %v, want metadata.ErrNotFound", err)
	}
	if live := h.liveObjects(); live != 0 {
		t.Errorf("%d remote shards remain, want 0", live)
	}
	if err := h.store.DeleteFile(t.Context(), file.ID); err != nil {
		t.Errorf("DeleteFile() again = %v, want nil", err)
	}
}

func TestAnInterruptedDeleteIsResumed(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	file := h.upload(t, "retry.bin", pattern(4*smallChunk+11, 9))
	chunks := h.chunks(t, file.ID)

	failing := h.nodes[chunks[0].NodeID]
	failing.mu.Lock()
	failing.failDelete = true
	failing.mu.Unlock()

	if err := h.store.DeleteFile(t.Context(), file.ID); err == nil {
		t.Fatal("DeleteFile() = nil, want the injected failure")
	}
	stuck, err := h.meta.GetFile(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFile() after a failed delete = %v", err)
	}
	if stuck.Status != metadata.FileStatusDeleting {
		t.Errorf("status = %s, want deleting", stuck.Status)
	}

	failing.mu.Lock()
	failing.failDelete = false
	failing.mu.Unlock()

	if err := h.store.DeleteFile(t.Context(), file.ID); err != nil {
		t.Fatalf("DeleteFile() on retry = %v", err)
	}
	if _, err := h.meta.GetFile(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("GetFile() after retry = %v, want metadata.ErrNotFound", err)
	}
	if live := h.liveObjects(); live != 0 {
		t.Errorf("%d remote shards remain, want 0", live)
	}
}

func TestSweepReclaimsADeletingFileRegardlessOfAge(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	file := h.upload(t, "sweep.bin", pattern(2*smallChunk+3, 10))

	file.Status = metadata.FileStatusDeleting
	file.UpdatedAt = h.now
	if err := h.meta.UpdateFile(t.Context(), file); err != nil {
		t.Fatalf("UpdateFile() = %v", err)
	}

	swept, err := h.store.SweepAbandoned(t.Context(), time.Hour)
	if err != nil {
		t.Fatalf("SweepAbandoned() = %v", err)
	}
	if swept != 1 {
		t.Errorf("SweepAbandoned() = %d, want 1", swept)
	}
	if _, err := h.meta.GetFile(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("GetFile() after sweep = %v, want metadata.ErrNotFound", err)
	}
	if live := h.liveObjects(); live != 0 {
		t.Errorf("%d remote shards remain, want 0", live)
	}
}

func TestDeleteFileRemovesAnInlineBlob(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	h.store.inlineThreshold = 64 << 10

	file := h.upload(t, "inline-delete.bin", pattern(100, 11))
	if _, err := h.meta.GetFileBlob(t.Context(), file.ID); err != nil {
		t.Fatalf("GetFileBlob() before delete = %v", err)
	}

	if err := h.store.DeleteFile(t.Context(), file.ID); err != nil {
		t.Fatalf("DeleteFile() = %v", err)
	}
	if _, err := h.meta.GetFileBlob(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("GetFileBlob() after delete = %v, want metadata.ErrNotFound", err)
	}
}

func (h *harness) liveObjects() int {
	total := 0
	for _, node := range h.nodes {
		total += node.live()
	}
	return total
}

func TestRepairPoolSkipsInlineObjects(t *testing.T) {
	t.Parallel()

	h := newHarness(t, harnessOpts{k: 2, m: 2, chunk: smallChunk, nodes: 4})
	h.store.inlineThreshold = 64 << 10

	file := h.upload(t, "inline-repair.bin", pattern(100, 12))
	results, err := h.store.RepairPool(t.Context(), h.pool.ID)
	if err != nil {
		t.Fatalf("RepairPool() = %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("RepairPool() returned %d results, want 1", len(results))
	}
	if results[0].FileID != file.ID || !results[0].Healthy {
		t.Errorf("RepairPool() = %+v, want %s healthy", results[0], file.ID)
	}
}
