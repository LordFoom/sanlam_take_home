package sqlite

import (
	"context"

	"LordFoom/points-wallet/internal/wallet"
)

// Adjust applies an admin balance adjustment as an 'adjust' ledger row. amount is
// signed (may be negative to deduct). Like earn/spend it is ref-idempotent and
// subject to no-negative-balance. The reason is recorded in the audit trail.
func (s *Store) Adjust(ctx context.Context, ref, accountID string, amount int64, reason string) (wallet.Result, error) {
	if amount == 0 {
		return s.rejectNoTx(ctx, ref, accountID, "amount must be non-zero", wallet.ErrInvalidAmount)
	}
	acceptReason := reason
	if acceptReason == "" {
		acceptReason = "adjustment"
	}
	// occurredAt defaults to now inside applyLedger (an adjustment has no separate
	// business time).
	return s.applyLedger(ctx, ref, accountID, wallet.Adjust, amount, s.now(), acceptReason)
}
