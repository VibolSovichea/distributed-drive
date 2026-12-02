package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

const credentialColumns = `access_key, account_id, secret_enc, secret_nonce, created_at, revoked_at`

const (
	insertCredentialSQL = `INSERT INTO credentials (` + credentialColumns + `)
		VALUES (?, ?, ?, ?, ?, ?)`

	selectCredentialSQL = `SELECT ` + credentialColumns + ` FROM credentials
		WHERE access_key = ?`

	listAccountCredentialsSQL = `SELECT ` + credentialColumns + ` FROM credentials
		WHERE account_id = ? ORDER BY created_at ASC, access_key ASC`

	revokeCredentialSQL = `UPDATE credentials SET revoked_at = ? WHERE access_key = ?`
)

func (s *Store) CreateCredential(ctx context.Context, credential metadata.Credential) error {
	if err := credential.Validate(); err != nil {
		return err
	}
	if err := s.requireExists(ctx, "account", existAccountSQL, credential.AccountID); err != nil {
		return err
	}

	_, err := s.exec(ctx, "create credential", insertCredentialSQL,
		credential.AccessKey, credential.AccountID, credential.SecretEnc,
		credential.SecretNonce, credential.CreatedAt.UnixNano(), revokedAtNanos(credential.RevokedAt),
	)
	return err
}

func (s *Store) GetCredential(ctx context.Context, accessKey string) (metadata.Credential, error) {
	credential, err := scanCredential(s.db.QueryRowContext(ctx, selectCredentialSQL, accessKey))
	if errors.Is(err, sql.ErrNoRows) {
		return metadata.Credential{}, notFound("credential", accessKey)
	}
	if err != nil {
		return metadata.Credential{}, classify("get credential", err)
	}
	return credential, nil
}

func (s *Store) ListAccountCredentials(ctx context.Context, accountID string) ([]metadata.Credential, error) {
	rows, err := s.query(ctx, "list account credentials", listAccountCredentialsSQL, accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	credentials := make([]metadata.Credential, 0)
	for rows.Next() {
		credential, err := scanCredential(rows)
		if err != nil {
			return nil, classify("list account credentials", err)
		}
		credentials = append(credentials, credential)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list account credentials", err)
	}
	return credentials, nil
}

func (s *Store) RevokeCredential(ctx context.Context, accessKey string, at time.Time) error {
	res, err := s.exec(ctx, "revoke credential", revokeCredentialSQL, at.UnixNano(), accessKey)
	if err != nil {
		return err
	}
	return requireOneRow(res, "revoke credential", "credential", accessKey)
}

func scanCredential(row scanner) (metadata.Credential, error) {
	var (
		credential metadata.Credential
		createdAt  int64
		revokedAt  sql.NullInt64
	)

	if err := row.Scan(
		&credential.AccessKey, &credential.AccountID, &credential.SecretEnc,
		&credential.SecretNonce, &createdAt, &revokedAt,
	); err != nil {
		return metadata.Credential{}, err
	}

	credential.CreatedAt = unixNanoToTime(createdAt)
	if revokedAt.Valid {
		at := unixNanoToTime(revokedAt.Int64)
		credential.RevokedAt = &at
	}
	return credential, nil
}

func revokedAtNanos(at *time.Time) any {
	if at == nil {
		return nil
	}
	return at.UnixNano()
}
