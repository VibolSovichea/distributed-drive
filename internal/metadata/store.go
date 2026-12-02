package metadata

import (
	"context"
	"time"
)

type Store interface {
	CreatePool(ctx context.Context, pool Pool) error
	GetPool(ctx context.Context, id string) (Pool, error)
	GetPoolByName(ctx context.Context, name string) (Pool, error)
	GetPoolByBucketName(ctx context.Context, bucketName string) (Pool, error)
	ListPools(ctx context.Context) ([]Pool, error)
	ListAccountPools(ctx context.Context, accountID string) ([]Pool, error)
	UpdatePool(ctx context.Context, pool Pool) error
	DeletePool(ctx context.Context, id string) error

	CreateAccount(ctx context.Context, account Account) error
	GetAccount(ctx context.Context, id string) (Account, error)
	ListAccounts(ctx context.Context) ([]Account, error)
	UpdateAccount(ctx context.Context, account Account) error

	CreateCredential(ctx context.Context, credential Credential) error
	GetCredential(ctx context.Context, accessKey string) (Credential, error)
	ListAccountCredentials(ctx context.Context, accountID string) ([]Credential, error)
	RevokeCredential(ctx context.Context, accessKey string, at time.Time) error

	CreateNode(ctx context.Context, node Node) error
	GetNode(ctx context.Context, id string) (Node, error)
	ListNodes(ctx context.Context) ([]Node, error)
	UpdateNode(ctx context.Context, node Node) error
	DeleteNode(ctx context.Context, id string) error

	AddNodeToPool(ctx context.Context, poolID, nodeID string, at time.Time) error
	RemoveNodeFromPool(ctx context.Context, poolID, nodeID string) error
	ListPoolNodes(ctx context.Context, poolID string) ([]Node, error)
	ListPoolsForNode(ctx context.Context, nodeID string) ([]Pool, error)
	IsNodeInPool(ctx context.Context, poolID, nodeID string) (bool, error)

	CreateFile(ctx context.Context, file File) error
	GetFile(ctx context.Context, id string) (File, error)
	GetFileByObjectKey(ctx context.Context, poolID, objectKey string) (File, error)
	ListPoolFiles(ctx context.Context, poolID string) ([]File, error)
	UpdateFile(ctx context.Context, file File) error
	DeleteFile(ctx context.Context, id string) error

	// PutFileBlob stores a small object inline instead of sharding it. The
	// blob is deleted with the file row.
	PutFileBlob(ctx context.Context, fileID string, data []byte) error
	GetFileBlob(ctx context.Context, fileID string) ([]byte, error)

	CreateSegments(ctx context.Context, segments []Segment) error
	ListFileSegments(ctx context.Context, fileID string) ([]Segment, error)
	DeleteFileSegments(ctx context.Context, fileID string) error

	CreateMultipartUpload(ctx context.Context, upload MultipartUpload) error
	GetMultipartUpload(ctx context.Context, id string) (MultipartUpload, error)
	ListPoolMultipartUploads(ctx context.Context, poolID string) ([]MultipartUpload, error)
	UpdateMultipartUpload(ctx context.Context, upload MultipartUpload) error
	DeleteMultipartUpload(ctx context.Context, id string) error

	PutMultipartPart(ctx context.Context, part MultipartPart) error
	GetMultipartPart(ctx context.Context, uploadID string, partNumber int) (MultipartPart, error)
	ListMultipartParts(ctx context.Context, uploadID string) ([]MultipartPart, error)
	DeleteMultipartPart(ctx context.Context, uploadID string, partNumber int) error

	CreateChunks(ctx context.Context, chunks []Chunk) error
	GetFileChunks(ctx context.Context, fileID string) ([]Chunk, error)
	GetNodeChunks(ctx context.Context, nodeID string) ([]Chunk, error)

	ReplaceChunk(ctx context.Context, chunk Chunk) error

	DeleteFileChunks(ctx context.Context, fileID string) error

	CountFileChunks(ctx context.Context, fileID string) (data, parity int, err error)

	WithTx(ctx context.Context, fn func(ctx context.Context, tx Store) error) error

	Ping(ctx context.Context) error

	Close() error
}
