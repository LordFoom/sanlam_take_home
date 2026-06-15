package sqlite

import (
	"context"
	"errors"
	"testing"

	"LordFoom/points-wallet/internal/wallet"
)

func TestApplyEarnThenSpend(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	res, err := st.ApplyTransaction(ctx, earn("tx-1", "member-123", 150))
	if err != nil {
		t.Fatalf("earn: %v", err)
	}
	if res.Outcome != wallet.OutcomeAccepted || res.Balance != 150 {
		t.Fatalf("earn result = %+v, want accepted balance 150", res)
	}

	res, err = st.ApplyTransaction(ctx, spend("tx-2", "member-123", 50))
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	if res.Outcome != wallet.OutcomeAccepted || res.Balance != 100 {
		t.Fatalf("spend result = %+v, want accepted balance 100", res)
	}

	if got := mustBalance(t, st, "member-123"); got != 100 {
		t.Errorf("persisted balance = %d, want 100", got)
	}
	assertReconciled(t, st)
}

func TestApplySpendInsufficientPoints(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	res, err := st.ApplyTransaction(ctx, spend("tx-1", "member-123", 50))
	if !errors.Is(err, wallet.ErrInsufficientPoints) {
		t.Fatalf("error = %v, want ErrInsufficientPoints", err)
	}
	if res.Outcome != wallet.OutcomeRejected {
		t.Errorf("outcome = %q, want rejected", res.Outcome)
	}
	if got := mustBalance(t, st, "member-123"); got != 0 {
		t.Errorf("balance after rejected spend = %d, want 0", got)
	}
	// the rejected spend must not have left a ledger row
	if n := ledgerCount(t, st, "member-123"); n != 0 {
		t.Errorf("ledger rows = %d, want 0", n)
	}
	assertReconciled(t, st)
}

func TestApplyDuplicateRefIsNotDoubleCounted(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	if _, err := st.ApplyTransaction(ctx, earn("tx-1", "member-123", 100)); err != nil {
		t.Fatalf("first earn: %v", err)
	}

	res, err := st.ApplyTransaction(ctx, earn("tx-1", "member-123", 100))
	if !errors.Is(err, wallet.ErrDuplicateRef) {
		t.Fatalf("error = %v, want ErrDuplicateRef", err)
	}
	if res.Outcome != wallet.OutcomeDuplicate || res.Balance != 100 {
		t.Fatalf("duplicate result = %+v, want duplicate balance 100", res)
	}
	if got := mustBalance(t, st, "member-123"); got != 100 {
		t.Errorf("balance = %d, want 100 (not double-counted)", got)
	}
	if n := ledgerCount(t, st, "member-123"); n != 1 {
		t.Errorf("ledger rows = %d, want 1", n)
	}
	assertReconciled(t, st)
}

func TestApplyAccountNotFound(t *testing.T) {
	st := openTemp(t)
	res, err := st.ApplyTransaction(context.Background(), earn("tx-1", "ghost", 100))
	if !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Fatalf("error = %v, want ErrAccountNotFound", err)
	}
	if res.Outcome != wallet.OutcomeRejected {
		t.Errorf("outcome = %q, want rejected", res.Outcome)
	}
}

func TestApplyInvalidInput(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	bad := wallet.Transaction{Ref: "tx-1", AccountID: "member-123", Kind: wallet.Kind("topup"), Points: 10}
	if _, err := st.ApplyTransaction(ctx, bad); !errors.Is(err, wallet.ErrInvalidKind) {
		t.Errorf("invalid kind error = %v, want ErrInvalidKind", err)
	}

	zero := wallet.Transaction{Ref: "tx-2", AccountID: "member-123", Kind: wallet.Earn, Points: 0}
	if _, err := st.ApplyTransaction(ctx, zero); !errors.Is(err, wallet.ErrInvalidPoints) {
		t.Errorf("zero points error = %v, want ErrInvalidPoints", err)
	}
}

func TestApplyWritesAuditTrail(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	st.ApplyTransaction(ctx, earn("tx-1", "member-123", 100))  // accepted
	st.ApplyTransaction(ctx, earn("tx-1", "member-123", 100))  // duplicate
	st.ApplyTransaction(ctx, spend("tx-2", "member-123", 999)) // rejected (insufficient)

	counts := auditCounts(t, st)
	for outcome, want := range map[wallet.Outcome]int{
		wallet.OutcomeAccepted:  1,
		wallet.OutcomeDuplicate: 1,
		wallet.OutcomeRejected:  1,
	} {
		if counts[string(outcome)] != want {
			t.Errorf("audit %q = %d, want %d (all: %v)", outcome, counts[string(outcome)], want, counts)
		}
	}
}

// --- test helpers ---

func earn(ref, account string, points int64) wallet.Transaction {
	return wallet.Transaction{Ref: ref, AccountID: account, Kind: wallet.Earn, Points: points}
}

func spend(ref, account string, points int64) wallet.Transaction {
	return wallet.Transaction{Ref: ref, AccountID: account, Kind: wallet.Spend, Points: points}
}

func mustCreate(t *testing.T, st *Store, id, name string) {
	t.Helper()
	if err := st.CreateAccount(context.Background(), wallet.Account{AccountID: id, Name: name}); err != nil {
		t.Fatalf("create account %q: %v", id, err)
	}
}

func mustBalance(t *testing.T, st *Store, id string) int64 {
	t.Helper()
	a, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("get account %q: %v", id, err)
	}
	return a.Balance
}

func ledgerCount(t *testing.T, st *Store, accountID string) int {
	t.Helper()
	var n int
	err := st.db.QueryRow(
		`SELECT count(*) FROM transactions t
		 JOIN accounts a ON a.id = t.account_id_fk
		 WHERE a.account_id = ?`, accountID,
	).Scan(&n)
	if err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	return n
}

func auditCounts(t *testing.T, st *Store) map[string]int {
	t.Helper()
	rows, err := st.db.Query(`SELECT outcome, count(*) FROM audit_log GROUP BY outcome`)
	if err != nil {
		t.Fatalf("audit counts: %v", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var outcome string
		var n int
		if err := rows.Scan(&outcome, &n); err != nil {
			t.Fatalf("scan audit count: %v", err)
		}
		out[outcome] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	return out
}

// assertReconciled checks the core invariant for every account: the cached
// balance equals the sum of its ledger amounts.
func assertReconciled(t *testing.T, st *Store) {
	t.Helper()
	rows, err := st.db.Query(`SELECT a.account_id, a.balance,
		COALESCE((SELECT SUM(amount) FROM transactions WHERE account_id_fk = a.id), 0)
		FROM accounts a`)
	if err != nil {
		t.Fatalf("reconcile query: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var balance, sum int64
		if err := rows.Scan(&id, &balance, &sum); err != nil {
			t.Fatalf("reconcile scan: %v", err)
		}
		if balance != sum {
			t.Errorf("account %q: cached balance %d != SUM(amount) %d", id, balance, sum)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reconcile rows: %v", err)
	}
}
