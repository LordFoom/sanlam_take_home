package sqlite

import (
	"context"
	"errors"
	"testing"

	"LordFoom/points-wallet/internal/wallet"
)

func TestAdjustPositiveAndNegative(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")
	if _, err := st.ApplyTransaction(ctx, earn("tx-1", "member-123", 100)); err != nil {
		t.Fatalf("seed earn: %v", err)
	}

	res, err := st.Adjust(ctx, "adj-1", "member-123", 50, "promo correction")
	if err != nil {
		t.Fatalf("adjust +50: %v", err)
	}
	if res.Outcome != wallet.OutcomeAccepted || res.Balance != 150 {
		t.Fatalf("adjust +50 result = %+v, want accepted balance 150", res)
	}

	res, err = st.Adjust(ctx, "adj-2", "member-123", -30, "clawback")
	if err != nil {
		t.Fatalf("adjust -30: %v", err)
	}
	if res.Balance != 120 {
		t.Fatalf("adjust -30 balance = %d, want 120", res.Balance)
	}
	assertReconciled(t, st)
}

func TestAdjustBelowZeroRejected(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	res, err := st.Adjust(ctx, "adj-1", "member-123", -10, "oops")
	if !errors.Is(err, wallet.ErrInsufficientPoints) {
		t.Fatalf("error = %v, want ErrInsufficientPoints", err)
	}
	if res.Outcome != wallet.OutcomeRejected {
		t.Errorf("outcome = %q, want rejected", res.Outcome)
	}
	if got := mustBalance(t, st, "member-123"); got != 0 {
		t.Errorf("balance = %d, want 0", got)
	}
	assertReconciled(t, st)
}

func TestAdjustDuplicateRef(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	if _, err := st.Adjust(ctx, "adj-1", "member-123", 50, "grant"); err != nil {
		t.Fatalf("first adjust: %v", err)
	}
	res, err := st.Adjust(ctx, "adj-1", "member-123", 50, "grant")
	if !errors.Is(err, wallet.ErrDuplicateRef) {
		t.Fatalf("error = %v, want ErrDuplicateRef", err)
	}
	if res.Outcome != wallet.OutcomeDuplicate || res.Balance != 50 {
		t.Fatalf("duplicate result = %+v, want duplicate balance 50", res)
	}
	assertReconciled(t, st)
}

func TestAdjustZeroAmount(t *testing.T) {
	st := openTemp(t)
	mustCreate(t, st, "member-123", "Rina")
	if _, err := st.Adjust(context.Background(), "adj-1", "member-123", 0, "noop"); !errors.Is(err, wallet.ErrInvalidAmount) {
		t.Fatalf("error = %v, want ErrInvalidAmount", err)
	}
}

func TestAdjustAccountNotFound(t *testing.T) {
	st := openTemp(t)
	if _, err := st.Adjust(context.Background(), "adj-1", "ghost", 50, "grant"); !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Fatalf("error = %v, want ErrAccountNotFound", err)
	}
}

func TestAdjustRecordsKindAndReason(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")
	if _, err := st.Adjust(ctx, "adj-1", "member-123", 50, "promo correction"); err != nil {
		t.Fatalf("adjust: %v", err)
	}

	var kind string
	if err := st.db.QueryRow(`SELECT kind FROM transactions WHERE ref = ?`, "adj-1").Scan(&kind); err != nil {
		t.Fatalf("query kind: %v", err)
	}
	if kind != string(wallet.Adjust) {
		t.Errorf("ledger kind = %q, want %q", kind, wallet.Adjust)
	}

	var reason string
	if err := st.db.QueryRow(`SELECT reason FROM audit_log WHERE ref = ? AND outcome = ?`,
		"adj-1", string(wallet.OutcomeAccepted)).Scan(&reason); err != nil {
		t.Fatalf("query audit reason: %v", err)
	}
	if reason != "promo correction" {
		t.Errorf("audit reason = %q, want %q", reason, "promo correction")
	}
}
