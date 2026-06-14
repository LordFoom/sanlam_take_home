package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"LordFoom/points-wallet/internal/wallet"

	sqlitedrv "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Store implements the full wallet.Store contract.
var _ wallet.Store = (*Store)(nil)

// CreateAccount inserts a new account. The natural key account_id is UNIQUE, so a
// repeated id is reported as wallet.ErrAccountExists.
func (s *Store) CreateAccount(ctx context.Context, a wallet.Account) error {
	created := a.CreatedAt
	if created.IsZero() {
		created = s.now()
	}
	role := a.Role
	if role == "" {
		role = "member" // default; valid values enforced by the CHECK constraint
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO accounts(account_id, name, balance, role, created_at) VALUES(?, ?, ?, ?, ?)`,
		a.AccountID, a.Name, a.Balance, role, created.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		switch {
		case isUniqueViolation(err):
			return wallet.ErrAccountExists
		case isCheckViolation(err):
			return wallet.ErrInvalidRole
		}
		return fmt.Errorf("create account %q: %w", a.AccountID, err)
	}
	return nil
}

// GetAccount loads an account by its external account_id.
func (s *Store) GetAccount(ctx context.Context, id string) (wallet.Account, error) {
	var (
		a       wallet.Account
		created string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, name, balance, role, created_at FROM accounts WHERE account_id = ?`, id,
	).Scan(&a.AccountID, &a.Name, &a.Balance, &a.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return wallet.Account{}, wallet.ErrAccountNotFound
	}
	if err != nil {
		return wallet.Account{}, fmt.Errorf("get account %q: %w", id, err)
	}
	a.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return wallet.Account{}, fmt.Errorf("parse created_at for %q: %w", id, err)
	}
	return a, nil
}

// UpdateAccount updates an account's name and returns the refreshed account.
// account_id is the identity and balance is ledger-controlled, so neither is
// touched here. Returns wallet.ErrAccountNotFound if the account does not exist.
func (s *Store) UpdateAccount(ctx context.Context, accountID, name string) (wallet.Account, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET name = ? WHERE account_id = ?`, name, accountID,
	)
	if err != nil {
		return wallet.Account{}, fmt.Errorf("update account %q: %w", accountID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return wallet.Account{}, fmt.Errorf("update account %q rows: %w", accountID, err)
	}
	if n == 0 {
		return wallet.Account{}, wallet.ErrAccountNotFound
	}
	return s.GetAccount(ctx, accountID)
}

// SetAccountRole sets an account's access-control role and returns the refreshed
// account. Returns wallet.ErrAccountNotFound if the account does not exist, or
// wallet.ErrInvalidRole if role is not an allowed value.
func (s *Store) SetAccountRole(ctx context.Context, accountID, role string) (wallet.Account, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET role = ? WHERE account_id = ?`, role, accountID,
	)
	if err != nil {
		if isCheckViolation(err) {
			return wallet.Account{}, wallet.ErrInvalidRole
		}
		return wallet.Account{}, fmt.Errorf("set role for %q: %w", accountID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return wallet.Account{}, fmt.Errorf("set role for %q rows: %w", accountID, err)
	}
	if n == 0 {
		return wallet.Account{}, wallet.ErrAccountNotFound
	}
	return s.GetAccount(ctx, accountID)
}

// isUniqueViolation reports whether err is a SQLite UNIQUE / PRIMARY KEY
// constraint failure. This (and isCheckViolation) is the one place that inspects
// driver-specific error codes; it is kept inside the engine package so the rest
// of the app stays driver-agnostic (a Postgres store would have its own
// equivalent mapping to the same domain errors).
func isUniqueViolation(err error) bool {
	var se *sqlitedrv.Error
	if errors.As(err, &se) {
		switch se.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
			return true
		}
	}
	return false
}

// isCheckViolation reports whether err is a SQLite CHECK constraint failure
// (used to map a bad role value to wallet.ErrInvalidRole).
func isCheckViolation(err error) bool {
	var se *sqlitedrv.Error
	if errors.As(err, &se) {
		return se.Code() == sqlite3.SQLITE_CONSTRAINT_CHECK
	}
	return false
}
