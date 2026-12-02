package sqlite

import (
	"bytes"
	"errors"
	"testing"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

func TestPutAndGetFileBlob(t *testing.T) {
	s := newStore(t)
	pool := mustCreatePool(t, s, "blobs")
	file := mustCreateFile(t, s, pool.ID, "small.bin")

	want := []byte("small enough to inline")
	if err := s.PutFileBlob(t.Context(), file.ID, want); err != nil {
		t.Fatalf("PutFileBlob() = %v", err)
	}

	got, err := s.GetFileBlob(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFileBlob() = %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("GetFileBlob() = %q, want %q", got, want)
	}
}

func TestPutFileBlobReplacesTheOldBlob(t *testing.T) {
	s := newStore(t)
	pool := mustCreatePool(t, s, "blobs")
	file := mustCreateFile(t, s, pool.ID, "small.bin")

	if err := s.PutFileBlob(t.Context(), file.ID, []byte("old")); err != nil {
		t.Fatalf("PutFileBlob() = %v", err)
	}
	if err := s.PutFileBlob(t.Context(), file.ID, []byte("new")); err != nil {
		t.Fatalf("PutFileBlob() again = %v", err)
	}

	got, err := s.GetFileBlob(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFileBlob() = %v", err)
	}
	if string(got) != "new" {
		t.Errorf("GetFileBlob() = %q, want %q", got, "new")
	}
}

func TestGetMissingFileBlobReturnsNotFound(t *testing.T) {
	s := newStore(t)
	pool := mustCreatePool(t, s, "blobs")
	file := mustCreateFile(t, s, pool.ID, "small.bin")

	if _, err := s.GetFileBlob(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("GetFileBlob() = %v, want metadata.ErrNotFound", err)
	}
}

func TestDeletingAFileCascadesToItsBlob(t *testing.T) {
	s := newStore(t)
	pool := mustCreatePool(t, s, "blobs")
	file := mustCreateFile(t, s, pool.ID, "small.bin")

	if err := s.PutFileBlob(t.Context(), file.ID, []byte("data")); err != nil {
		t.Fatalf("PutFileBlob() = %v", err)
	}
	if err := s.DeleteFile(t.Context(), file.ID); err != nil {
		t.Fatalf("DeleteFile() = %v", err)
	}

	if _, err := s.GetFileBlob(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("GetFileBlob() after delete = %v, want metadata.ErrNotFound", err)
	}
}

func TestDeletingAPoolCascadesToFileBlobs(t *testing.T) {
	s := newStore(t)
	pool := mustCreatePool(t, s, "blobs")
	file := mustCreateFile(t, s, pool.ID, "small.bin")

	if err := s.PutFileBlob(t.Context(), file.ID, []byte("data")); err != nil {
		t.Fatalf("PutFileBlob() = %v", err)
	}
	if err := s.DeletePool(t.Context(), pool.ID); err != nil {
		t.Fatalf("DeletePool() = %v", err)
	}

	if _, err := s.GetFileBlob(t.Context(), file.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("GetFileBlob() after pool delete = %v, want metadata.ErrNotFound", err)
	}
}

func TestPutFileBlobRequiresAFile(t *testing.T) {
	s := newStore(t)

	if err := s.PutFileBlob(t.Context(), "missing", []byte("data")); !isNotFound(err) && !isInvalid(err) {
		t.Fatalf("PutFileBlob() = %v, want a foreign-key error", err)
	}
}
