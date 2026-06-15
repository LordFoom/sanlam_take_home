package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"LordFoom/points-wallet/internal/wallet"
)

// ApplyTransaction records an earn or spend against an account. See applyLedger
// for the atomic invariants (idempotency, no-negative-balance, consistent
// balance) that it enforces. Returns the matching sentinel error on the
// non-accepted paths so callers can branch on errors.Is.
func (s *Store) ApplyTransaction(ctx context.Context, tx wallet.Transaction) (wallet.Result, error) {
	// Input-shape validation. The store is the safety net (there is no separate
	// service layer). These never reach the ledger, so they are always rejected,
	// never duplicates.
	if !tx.Kind.Valid() {
		return s.rejectNoTx(ctx, tx.Ref, tx.AccountID, "invalid kind: "+string(tx.Kind), wallet.ErrInvalidKind)
	}
	if tx.Points <= 0 {
		return s.rejectNoTx(ctx, tx.Ref, tx.AccountID, "points must be positive", wallet.ErrInvalidPoints)
	}
	return s.applyLedger(ctx, tx.Ref, tx.AccountID, tx.Kind, signedAmount(tx), tx.OccurredAt, "applied")
}

// applyLedger is the shared atomic core behind ApplyTransaction and Adjust. It
// writes one ledger row and updates the cached balance inside a single immediate
// (write-locked) transaction, enforcing:
//
//   - ref idempotency: a ref already in the ledger is a no-op duplicate;
//   - no negative balance: an amount that would drop below zero is rejected;
//   - consistent balance: the ledger insert and balance update commit together,
//     so balance == SUM(amount) always holds.
//
// amount is the signed ledger amount; kind labels it. occurredAt is the business
// time (defaults to now). acceptReason is recorded in the audit trail on success.
// Every attempt — accepted, duplicate, or rejected — is audited.
func (s *Store) applyLedger(
	ctx context.Context,
	ref, accountID string,
	kind wallet.Kind,
	amount int64,
	occurredAt time.Time,
	acceptReason string,
) (wallet.Result, error) {
	dbtx, err := s.db.BeginTx(ctx, nil) // _txlock=immediate => grabs the write lock now
	if err != nil {
		return wallet.Result{}, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback() // safety net; explicit Commit/Rollback below makes this a no-op

	pk, balance, err := lookupAccount(ctx, dbtx, accountID)
	if errors.Is(err, wallet.ErrAccountNotFound) {
		dbtx.Rollback()
		return s.rejectNoTx(ctx, ref, accountID, "account not found", wallet.ErrAccountNotFound)
	}
	if err != nil {
		return wallet.Result{}, err
	}

	// Idempotency: a ref already present means this was applied before.
	exists, err := refExists(ctx, dbtx, ref)
	if err != nil {
		return wallet.Result{}, err
	}
	if exists {
		dbtx.Rollback()
		res := wallet.Result{Outcome: wallet.OutcomeDuplicate, Reason: "ref already applied", Balance: balance}
		s.auditBestEffort(ctx, wallet.AuditEntry{Ref: ref, AccountID: accountID, Outcome: res.Outcome, Reason: res.Reason})
		return res, wallet.ErrDuplicateRef
	}

	newBalance := balance + amount
	if newBalance < 0 {
		dbtx.Rollback()
		return s.rejectNoTx(ctx, ref, accountID, "insufficient points", wallet.ErrInsufficientPoints)
	}

	if occurredAt.IsZero() {
		occurredAt = s.now()
	}
	now := s.now()

	if _, err := dbtx.ExecContext(ctx,
		`INSERT INTO transactions(ref, account_id_fk, kind, amount, occurred_at, applied_at)
		 VALUES(?, ?, ?, ?, ?, ?)`,
		ref, pk, string(kind), amount,
		occurredAt.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano),
	); err != nil {
		return wallet.Result{}, fmt.Errorf("insert %s %q: %w", kind, ref, err)
	}
	if _, err := dbtx.ExecContext(ctx,
		`UPDATE accounts SET balance = ? WHERE id = ?`, newBalance, pk,
	); err != nil {
		return wallet.Result{}, fmt.Errorf("update balance for %q: %w", accountID, err)
	}
	// Audit the acceptance inside the same transaction, so for the happy path the
	// trail is atomic with the ledger.
	if err := insertAudit(ctx, dbtx, wallet.AuditEntry{
		Ref: ref, AccountID: accountID, Outcome: wallet.OutcomeAccepted, Reason: acceptReason, At: now,
	}); err != nil {
		return wallet.Result{}, fmt.Errorf("audit accepted %q: %w", ref, err)
	}
	if err := dbtx.Commit(); err != nil {
		return wallet.Result{}, fmt.Errorf("commit %q: %w", ref, err)
	}
	return wallet.Result{Outcome: wallet.OutcomeAccepted, Reason: acceptReason, Balance: newBalance}, nil
}

// rejectNoTx records a rejected attempt (best-effort audit) and returns the
// rejection Result plus retErr. Used where no main transaction holds the write
// lock (input validation) or after it has already been rolled back.
func (s *Store) rejectNoTx(ctx context.Context, ref, accountID, reason string, retErr error) (wallet.Result, error) {
	res := wallet.Result{Outcome: wallet.OutcomeRejected, Reason: reason}
	s.auditBestEffort(ctx, wallet.AuditEntry{Ref: ref, AccountID: accountID, Outcome: res.Outcome, Reason: reason})
	return res, retErr
}

// auditBestEffort writes an audit row, ignoring any error: the audit trail must
// never fail the primary operation (whose outcome is already decided/committed).
func (s *Store) auditBestEffort(ctx context.Context, e wallet.AuditEntry) {
	_ = s.Audit(ctx, e)
}

// signedAmount maps the wire form (positive Points + Kind) to the signed ledger
// amount: earn is positive, spend is negative.
func signedAmount(tx wallet.Transaction) int64 {
	if tx.Kind == wallet.Spend {
		return -tx.Points
	}
	return tx.Points
}

// lookupAccount returns the surrogate id and current balance for an account_id.
func lookupAccount(ctx context.Context, q rowQuerier, accountID string) (pk, balance int64, err error) {
	err = q.QueryRowContext(ctx,
		`SELECT id, balance FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&pk, &balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, wallet.ErrAccountNotFound
	}
	if err != nil {
		return 0, 0, fmt.Errorf("lookup account %q: %w", accountID, err)
	}
	return pk, balance, nil
}

// refExists reports whether a transaction with this ref is already in the ledger.
func refExists(ctx context.Context, q rowQuerier, ref string) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM transactions WHERE ref = ?`, ref).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check ref %q: %w", ref, err)
	}
	return true, nil
}

// rowQuerier is satisfied by both *sql.DB and *sql.Tx, so read helpers work
// inside or outside a transaction.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
