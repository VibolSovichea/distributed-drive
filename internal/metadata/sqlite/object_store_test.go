package sqlite

import (
	"bytes"
	"testing"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/id"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

func newAccount(name string) metadata.Account {
	return metadata.Account{
		ID:        id.New(),
		Name:      name,
		CreatedAt: testTime,
		UpdatedAt: testTime,
	}
}

func mustCreateAccount(t *testing.T, s metadata.Store, name string) metadata.Account {
	t.Helper()

	account := newAccount(name)
	if err := s.CreateAccount(t.Context(), account); err != nil {
		t.Fatalf("CreateAccount(%q) error = %v, want nil", name, err)
	}
	return account
}

func newBucketPool(accountID, bucketName string) metadata.Pool {
	return metadata.Pool{
		ID:           id.New(),
		Name:         bucketName,
		BucketName:   bucketName,
		AccountID:    accountID,
		DataChunks:   4,
		ParityChunks: 2,
		ChunkSize:    1 << 20,
		CreatedAt:    testTime,
		UpdatedAt:    testTime,
	}
}

func mustCreateBucket(t *testing.T, s metadata.Store, accountID, bucketName string) metadata.Pool {
	t.Helper()

	pool := newBucketPool(accountID, bucketName)
	if err := s.CreatePool(t.Context(), pool); err != nil {
		t.Fatalf("CreatePool(%q) error = %v, want nil", bucketName, err)
	}
	return pool
}

func TestAccountRoundTrip(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	want := mustCreateAccount(t, s, "team")

	got, err := s.GetAccount(t.Context(), want.ID)
	if err != nil {
		t.Fatalf("GetAccount() error = %v, want nil", err)
	}
	if got.Name != want.Name {
		t.Errorf("Name = %q, want %q", got.Name, want.Name)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want.CreatedAt)
	}

	list, err := s.ListAccounts(t.Context())
	if err != nil {
		t.Fatalf("ListAccounts() error = %v, want nil", err)
	}
	if len(list) != 1 || list[0].ID != want.ID {
		t.Errorf("ListAccounts() = %+v, want the created account", list)
	}
}

func TestAccountNameCanBeUpdated(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "old")
	account.Name = "new"
	account.UpdatedAt = testTime.Add(time.Hour)

	if err := s.UpdateAccount(t.Context(), account); err != nil {
		t.Fatalf("UpdateAccount() error = %v, want nil", err)
	}
	got, err := s.GetAccount(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("GetAccount() error = %v, want nil", err)
	}
	if got.Name != "new" {
		t.Errorf("Name = %q, want %q", got.Name, "new")
	}
}

func TestMissingAccountIsNotFound(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	if _, err := s.GetAccount(t.Context(), id.New()); !isNotFound(err) {
		t.Errorf("GetAccount() error = %v, want metadata.ErrNotFound", err)
	}
}

func TestCredentialStoresEncryptedBlobs(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	want := metadata.Credential{
		AccessKey:   "DD0EXAMPLE",
		AccountID:   account.ID,
		SecretEnc:   []byte("ciphertext-bytes"),
		SecretNonce: []byte("nonce-bytes!"),
		CreatedAt:   testTime,
	}
	if err := s.CreateCredential(t.Context(), want); err != nil {
		t.Fatalf("CreateCredential() error = %v, want nil", err)
	}

	got, err := s.GetCredential(t.Context(), want.AccessKey)
	if err != nil {
		t.Fatalf("GetCredential() error = %v, want nil", err)
	}
	if !bytes.Equal(got.SecretEnc, want.SecretEnc) {
		t.Errorf("SecretEnc = %x, want %x", got.SecretEnc, want.SecretEnc)
	}
	if !bytes.Equal(got.SecretNonce, want.SecretNonce) {
		t.Errorf("SecretNonce = %x, want %x", got.SecretNonce, want.SecretNonce)
	}
	if got.Revoked() {
		t.Error("a fresh credential must not be revoked")
	}

	list, err := s.ListAccountCredentials(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("ListAccountCredentials() error = %v, want nil", err)
	}
	if len(list) != 1 || list[0].AccessKey != want.AccessKey {
		t.Errorf("ListAccountCredentials() = %+v, want the created credential", list)
	}
}

func TestRevokeCredentialIsPersisted(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	credential := metadata.Credential{
		AccessKey:   "DD0REVOKE",
		AccountID:   account.ID,
		SecretEnc:   []byte("ct"),
		SecretNonce: []byte("nonce"),
		CreatedAt:   testTime,
	}
	if err := s.CreateCredential(t.Context(), credential); err != nil {
		t.Fatalf("CreateCredential() error = %v, want nil", err)
	}

	at := testTime.Add(time.Hour)
	if err := s.RevokeCredential(t.Context(), credential.AccessKey, at); err != nil {
		t.Fatalf("RevokeCredential() error = %v, want nil", err)
	}

	got, err := s.GetCredential(t.Context(), credential.AccessKey)
	if err != nil {
		t.Fatalf("GetCredential() error = %v, want nil", err)
	}
	if !got.Revoked() {
		t.Fatal("Revoked() = false, want true")
	}
	if !got.RevokedAt.Equal(at) {
		t.Errorf("RevokedAt = %v, want %v", got.RevokedAt, at)
	}
}

func TestCredentialRequiresAnAccount(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	err := s.CreateCredential(t.Context(), metadata.Credential{
		AccessKey:   "DD0ORPHAN",
		AccountID:   id.New(),
		SecretEnc:   []byte("ct"),
		SecretNonce: []byte("nonce"),
		CreatedAt:   testTime,
	})
	if !isNotFound(err) {
		t.Errorf("CreateCredential() error = %v, want metadata.ErrNotFound", err)
	}
}

func TestBucketLookupByNameAndAccount(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	pool := mustCreateBucket(t, s, account.ID, "photos")

	got, err := s.GetPoolByBucketName(t.Context(), "photos")
	if err != nil {
		t.Fatalf("GetPoolByBucketName() error = %v, want nil", err)
	}
	if got.ID != pool.ID {
		t.Errorf("GetPoolByBucketName() = %q, want %q", got.ID, pool.ID)
	}
	if got.AccountID != account.ID || got.BucketName != "photos" {
		t.Errorf("bucket metadata = (%q, %q), want (%q, %q)",
			got.AccountID, got.BucketName, account.ID, "photos")
	}

	owned, err := s.ListAccountPools(t.Context(), account.ID)
	if err != nil {
		t.Fatalf("ListAccountPools() error = %v, want nil", err)
	}
	if len(owned) != 1 || owned[0].ID != pool.ID {
		t.Errorf("ListAccountPools() = %+v, want the created bucket", owned)
	}

	if _, err := s.GetPoolByBucketName(t.Context(), "missing"); !isNotFound(err) {
		t.Errorf("GetPoolByBucketName(missing) error = %v, want metadata.ErrNotFound", err)
	}
}

func TestBucketNamesAreUnique(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	mustCreateBucket(t, s, account.ID, "photos")

	err := s.CreatePool(t.Context(), newBucketPool(account.ID, "photos"))
	if !isConflict(err) {
		t.Fatalf("CreatePool() duplicate bucket error = %v, want metadata.ErrConflict", err)
	}
}

func TestObjectLookupByKey(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	pool := mustCreateBucket(t, s, account.ID, "photos")

	file := newFile(t, pool.ID, "ignored.bin")
	file.ObjectKey = "2026/cover photo.jpg"
	file.ETag = `"d41d8cd98f00b204e9800998ecf8427e"`
	file.ContentType = "image/jpeg"
	file.ShardLenTail = 4096
	if err := s.CreateFile(t.Context(), file); err != nil {
		t.Fatalf("CreateFile() error = %v, want nil", err)
	}

	got, err := s.GetFileByObjectKey(t.Context(), pool.ID, file.ObjectKey)
	if err != nil {
		t.Fatalf("GetFileByObjectKey() error = %v, want nil", err)
	}
	if got.ID != file.ID {
		t.Errorf("GetFileByObjectKey() = %q, want %q", got.ID, file.ID)
	}
	if got.ObjectKey != file.ObjectKey || got.ETag != file.ETag ||
		got.ContentType != file.ContentType || got.ShardLenTail != file.ShardLenTail {
		t.Errorf("object metadata did not round-trip: %+v", got)
	}
}

func TestObjectKeyIsUniquePerBucket(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	pool := mustCreateBucket(t, s, account.ID, "photos")

	first := newFile(t, pool.ID, "a.bin")
	first.ObjectKey = "same-key"
	if err := s.CreateFile(t.Context(), first); err != nil {
		t.Fatalf("CreateFile(first) error = %v, want nil", err)
	}

	second := newFile(t, pool.ID, "b.bin")
	second.ObjectKey = "same-key"
	if err := s.CreateFile(t.Context(), second); !isConflict(err) {
		t.Fatalf("CreateFile(duplicate key) error = %v, want metadata.ErrConflict", err)
	}
}

func TestObjectKeyIsFreedWhileDeleting(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	pool := mustCreateBucket(t, s, account.ID, "photos")

	file := newFile(t, pool.ID, "a.bin")
	file.ObjectKey = "same-key"
	if err := s.CreateFile(t.Context(), file); err != nil {
		t.Fatalf("CreateFile() error = %v, want nil", err)
	}

	file.Status = metadata.FileStatusDeleting
	file.UpdatedAt = testTime.Add(time.Hour)
	if err := s.UpdateFile(t.Context(), file); err != nil {
		t.Fatalf("UpdateFile() error = %v, want nil", err)
	}

	if _, err := s.GetFileByObjectKey(t.Context(), pool.ID, "same-key"); !isNotFound(err) {
		t.Errorf("GetFileByObjectKey() error = %v, want metadata.ErrNotFound", err)
	}

	replacement := newFile(t, pool.ID, "b.bin")
	replacement.ObjectKey = "same-key"
	if err := s.CreateFile(t.Context(), replacement); err != nil {
		t.Errorf("CreateFile() after the old key was freed error = %v, want nil", err)
	}
}

func TestSegmentsAreOrderedAndDeletable(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	pool := mustCreatePool(t, s, "primary")
	file := mustCreateFile(t, s, pool.ID, "large.bin")

	segments := []metadata.Segment{
		{FileID: file.ID, Index: 1, Size: 2 << 20, SHA256: "b", MD5: "b", CreatedAt: testTime},
		{FileID: file.ID, Index: 0, Size: 1 << 20, SHA256: "a", MD5: "a", CreatedAt: testTime},
	}
	if err := s.CreateSegments(t.Context(), segments); err != nil {
		t.Fatalf("CreateSegments() error = %v, want nil", err)
	}

	got, err := s.ListFileSegments(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("ListFileSegments() error = %v, want nil", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListFileSegments() = %d, want 2", len(got))
	}
	if got[0].Index != 0 || got[1].Index != 1 {
		t.Errorf("segments are not in index order: %+v", got)
	}

	if err := s.DeleteFileSegments(t.Context(), file.ID); err != nil {
		t.Fatalf("DeleteFileSegments() error = %v, want nil", err)
	}
	got, err = s.ListFileSegments(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("ListFileSegments() after delete error = %v, want nil", err)
	}
	if len(got) != 0 {
		t.Errorf("ListFileSegments() = %d after delete, want 0", len(got))
	}
}

func newMultipartUpload(t *testing.T, poolID, accountID string) metadata.MultipartUpload {
	t.Helper()
	return metadata.MultipartUpload{
		ID:          id.New(),
		PoolID:      poolID,
		ObjectKey:   "large.bin",
		AccountID:   accountID,
		ContentType: "application/octet-stream",
		ChunkSize:   1 << 20,
		CreatedAt:   testTime,
		UpdatedAt:   testTime,
	}
}

func TestMultipartUploadAndPartsLifecycle(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	account := mustCreateAccount(t, s, "team")
	pool := mustCreateBucket(t, s, account.ID, "photos")
	upload := newMultipartUpload(t, pool.ID, account.ID)

	if err := s.CreateMultipartUpload(t.Context(), upload); err != nil {
		t.Fatalf("CreateMultipartUpload() error = %v, want nil", err)
	}

	got, err := s.GetMultipartUpload(t.Context(), upload.ID)
	if err != nil {
		t.Fatalf("GetMultipartUpload() error = %v, want nil", err)
	}
	if got.ObjectKey != upload.ObjectKey || got.ChunkSize != upload.ChunkSize {
		t.Errorf("upload metadata did not round-trip: %+v", got)
	}

	uploads, err := s.ListPoolMultipartUploads(t.Context(), pool.ID)
	if err != nil {
		t.Fatalf("ListPoolMultipartUploads() error = %v, want nil", err)
	}
	if len(uploads) != 1 || uploads[0].ID != upload.ID {
		t.Errorf("ListPoolMultipartUploads() = %+v, want the created upload", uploads)
	}

	parts := []metadata.MultipartPart{
		{
			UploadID: upload.ID, PartNumber: 2, Size: 4096,
			ETag: `"second"`, SHA256: "s2", MD5: "m2", RemoteID: "r2", CreatedAt: testTime,
		},
		{
			UploadID: upload.ID, PartNumber: 1, Size: 5 << 20,
			ETag: `"first"`, SHA256: "s1", MD5: "m1", RemoteID: "r1", CreatedAt: testTime,
		},
	}
	for _, part := range parts {
		if err := s.PutMultipartPart(t.Context(), part); err != nil {
			t.Fatalf("PutMultipartPart(%d) error = %v, want nil", part.PartNumber, err)
		}
	}

	// Re-uploading a part number replaces the previous record.
	replacement := metadata.MultipartPart{
		UploadID: upload.ID, PartNumber: 1, Size: 6 << 20,
		ETag: `"replaced"`, SHA256: "s1b", MD5: "m1b", RemoteID: "r1b", CreatedAt: testTime,
	}
	if err := s.PutMultipartPart(t.Context(), replacement); err != nil {
		t.Fatalf("PutMultipartPart(replacement) error = %v, want nil", err)
	}

	listed, err := s.ListMultipartParts(t.Context(), upload.ID)
	if err != nil {
		t.Fatalf("ListMultipartParts() error = %v, want nil", err)
	}
	if len(listed) != 2 {
		t.Fatalf("ListMultipartParts() = %d, want 2", len(listed))
	}
	if listed[0].PartNumber != 1 || listed[1].PartNumber != 2 {
		t.Errorf("parts are not in number order: %+v", listed)
	}
	if listed[0].ETag != replacement.ETag || listed[0].RemoteID != replacement.RemoteID {
		t.Errorf("the re-uploaded part was not replaced: %+v", listed[0])
	}

	if err := s.DeleteMultipartUpload(t.Context(), upload.ID); err != nil {
		t.Fatalf("DeleteMultipartUpload() error = %v, want nil", err)
	}
	if _, err := s.GetMultipartUpload(t.Context(), upload.ID); !isNotFound(err) {
		t.Errorf("GetMultipartUpload() after delete error = %v, want metadata.ErrNotFound", err)
	}

	// The parts are removed by the ON DELETE CASCADE.
	partsLeft, err := s.ListMultipartParts(t.Context(), upload.ID)
	if !isNotFound(err) {
		t.Fatalf("ListMultipartParts() after delete error = %v, want metadata.ErrNotFound", err)
	}
	if len(partsLeft) != 0 {
		t.Errorf("ListMultipartParts() = %d after the upload was deleted, want 0", len(partsLeft))
	}
}

func TestChunkSegmentAndShardLengthRoundTrip(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	pool := mustCreatePool(t, s, "primary")
	file := mustCreateFile(t, s, pool.ID, "large.bin")
	node := mustCreateNode(t, s, "drive-a")

	chunk := newChunkInStripe(t, file.ID, node.ID, 1, 0)
	chunk.SegmentIndex = 3
	chunk.ShardLen = 2 << 20
	if err := s.CreateChunks(t.Context(), []metadata.Chunk{chunk}); err != nil {
		t.Fatalf("CreateChunks() error = %v, want nil", err)
	}

	got, err := s.GetFileChunks(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFileChunks() error = %v, want nil", err)
	}
	if len(got) != 1 {
		t.Fatalf("GetFileChunks() = %d, want 1", len(got))
	}
	if got[0].SegmentIndex != 3 {
		t.Errorf("SegmentIndex = %d, want 3", got[0].SegmentIndex)
	}
	if got[0].ShardLen != 2<<20 {
		t.Errorf("ShardLen = %d, want %d", got[0].ShardLen, int64(2<<20))
	}
}

func TestChunkShardLenDefaultsToSize(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	pool := mustCreatePool(t, s, "primary")
	file := mustCreateFile(t, s, pool.ID, "small.bin")
	node := mustCreateNode(t, s, "drive-a")

	chunk := newChunk(t, file.ID, node.ID, 0)
	chunk.ShardLen = 0
	if err := s.CreateChunks(t.Context(), []metadata.Chunk{chunk}); err != nil {
		t.Fatalf("CreateChunks() error = %v, want nil", err)
	}

	got, err := s.GetFileChunks(t.Context(), file.ID)
	if err != nil {
		t.Fatalf("GetFileChunks() error = %v, want nil", err)
	}
	if got[0].ShardLen != chunk.Size {
		t.Errorf("ShardLen = %d, want the chunk size %d", got[0].ShardLen, chunk.Size)
	}
}
