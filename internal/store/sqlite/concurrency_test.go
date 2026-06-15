package sqlite

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"LordFoom/points-wallet/internal/wallet"
)

// TestConcurrentEarnsStayCorrect fires many earns at one account from many
// goroutines. With unique refs all must be accepted and the final balance must
// equal their exact sum — i.e. no lost updates under contention.
func TestConcurrentEarnsStayCorrect(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	const n, each = 50, 10
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := st.ApplyTransaction(ctx, earn(fmt.Sprintf("tx-%d", i), "member-123", each)); err != nil {
				t.Errorf("concurrent earn %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	if got := mustBalance(t, st, "member-123"); got != n*each {
		t.Errorf("balance = %d, want %d", got, n*each)
	}
	assertReconciled(t, st)
}

// TestConcurrentSameRefAppliedOnce submits the SAME ref from many goroutines.
// Idempotency must hold under the race: exactly one accepted, the rest
// duplicates, and the amount applied exactly once.
func TestConcurrentSameRefAppliedOnce(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	const n = 50
	var wg sync.WaitGroup
	var accepted, duplicate int64
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := st.ApplyTransaction(ctx, earn("tx-dup", "member-123", 100))
			switch {
			case err == nil && res.Outcome == wallet.OutcomeAccepted:
				atomic.AddInt64(&accepted, 1)
			case errors.Is(err, wallet.ErrDuplicateRef):
				atomic.AddInt64(&duplicate, 1)
			default:
				t.Errorf("unexpected outcome=%v err=%v", res.Outcome, err)
			}
		}()
	}
	wg.Wait()

	if accepted != 1 {
		t.Errorf("accepted = %d, want 1", accepted)
	}
	if duplicate != n-1 {
		t.Errorf("duplicate = %d, want %d", duplicate, n-1)
	}
	if got := mustBalance(t, st, "member-123"); got != 100 {
		t.Errorf("balance = %d, want 100 (applied once)", got)
	}
	assertReconciled(t, st)
}

// TestConcurrentSpendsNeverGoNegative seeds a fixed balance, then fires more
// spend attempts than the points allow. The balance must never go negative and
// exactly the affordable number of spends may succeed.
func TestConcurrentSpendsNeverGoNegative(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")
	if _, err := st.ApplyTransaction(ctx, earn("seed", "member-123", 100)); err != nil {
		t.Fatalf("seed earn: %v", err)
	}

	const n, spendEach = 50, 10 // only 100/10 = 10 can succeed
	var wg sync.WaitGroup
	var accepted int64
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := st.ApplyTransaction(ctx, spend(fmt.Sprintf("s-%d", i), "member-123", spendEach))
			switch {
			case err == nil && res.Outcome == wallet.OutcomeAccepted:
				atomic.AddInt64(&accepted, 1)
			case errors.Is(err, wallet.ErrInsufficientPoints):
				// expected once points run out
			default:
				t.Errorf("unexpected outcome=%v err=%v", res.Outcome, err)
			}
		}(i)
	}
	wg.Wait()

	if accepted != 10 {
		t.Errorf("accepted spends = %d, want 10", accepted)
	}
	if got := mustBalance(t, st, "member-123"); got != 0 {
		t.Errorf("balance = %d, want 0 (never negative)", got)
	}
	assertReconciled(t, st)
}
