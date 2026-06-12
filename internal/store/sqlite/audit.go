package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"LordFoom/points-wallet/internal/wallet"
)

// Audit appends an entry to the audit trail as its own statement, so it persists
// independently of any transaction that may have been rolled back.
func (s *Store) Audit(ctx context.Context, e wallet.AuditEntry) error {
	if e.At.IsZero() {
		e.At = s.now()
	}
	return insertAudit(ctx, s.db, e)
}

// insertAudit writes one audit row using the given executor (a *sql.DB for
// standalone audits, or a *sql.Tx to make an accepted entry atomic with its
// ledger write).
func insertAudit(ctx context.Context, ex execer, e wallet.AuditEntry) error {
	_, err := ex.ExecContext(ctx,
		`INSERT INTO audit_log(ref, account_id, outcome, reason, at) VALUES(?, ?, ?, ?, ?)`,
		nullable(e.Ref), nullable(e.AccountID), string(e.Outcome), nullable(e.Reason),
		e.At.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("write audit: %w", err)
	}
	return nil
}

// nullable stores an empty string as SQL NULL (ref and account_id are nullable in
// audit_log, since a malformed attempt may lack either).
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// execer is satisfied by both *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}
