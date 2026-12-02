package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)

const accountColumns = `id, name, created_at, updated_at`

const (
	existAccountSQL = `SELECT 1 FROM accounts WHERE id = ?`

	insertAccountSQL = `INSERT INTO accounts (` + accountColumns + `)
		VALUES (?, ?, ?, ?)`

	selectAccountSQL = `SELECT ` + accountColumns + ` FROM accounts WHERE id = ?`

	listAccountsSQL = `SELECT ` + accountColumns + ` FROM accounts
		ORDER BY created_at ASC, id ASC`

	updateAccountSQL = `UPDATE accounts SET name = ?, updated_at = ? WHERE id = ?`
)

func (s *Store) CreateAccount(ctx context.Context, account metadata.Account) error {
	if err := account.Validate(); err != nil {
		return err
	}

	_, err := s.exec(ctx, "create account", insertAccountSQL,
		account.ID, account.Name, account.CreatedAt.UnixNano(), account.UpdatedAt.UnixNano(),
	)
	return err
}

func (s *Store) GetAccount(ctx context.Context, id string) (metadata.Account, error) {
	account, err := scanAccount(s.db.QueryRowContext(ctx, selectAccountSQL, id))
	if errors.Is(err, sql.ErrNoRows) {
		return metadata.Account{}, notFound("account", id)
	}
	if err != nil {
		return metadata.Account{}, classify("get account", err)
	}
	return account, nil
}

func (s *Store) ListAccounts(ctx context.Context) ([]metadata.Account, error) {
	rows, err := s.query(ctx, "list accounts", listAccountsSQL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	accounts := make([]metadata.Account, 0)
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			return nil, classify("list accounts", err)
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list accounts", err)
	}
	return accounts, nil
}

func (s *Store) UpdateAccount(ctx context.Context, account metadata.Account) error {
	if err := account.Validate(); err != nil {
		return err
	}

	res, err := s.exec(ctx, "update account", updateAccountSQL,
		account.Name, account.UpdatedAt.UnixNano(), account.ID,
	)
	if err != nil {
		return err
	}
	return requireOneRow(res, "update account", "account", account.ID)
}

func scanAccount(row scanner) (metadata.Account, error) {
	var (
		account   metadata.Account
		createdAt int64
		updatedAt int64
	)

	if err := row.Scan(&account.ID, &account.Name, &createdAt, &updatedAt); err != nil {
		return metadata.Account{}, err
	}

	account.CreatedAt = unixNanoToTime(createdAt)
	account.UpdatedAt = unixNanoToTime(updatedAt)
	return account, nil
}
