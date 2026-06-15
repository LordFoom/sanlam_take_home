// Package wallet holds the loyalty-points domain: the account and transaction
// types, the balance invariants expressed as errors, and the persistence
// contract (Store). It deliberately imports no database package — persistence
// lives behind the Store interface, so the storage engine (SQLite today,
// Postgres tomorrow) is a swappable detail and the domain stays testable
// without a real database.
package wallet

import (
	"context"
	"errors"
	"time"
)

// Kind is the type of a ledger entry.
//
// Earn and Spend are the user-submittable kinds (see Valid). Adjust is reserved
// for admin balance adjustments; it is a real ledger kind — so
// balance == SUM(amount) still holds — but it is not something a member or CSV
// row may submit, which is why Valid rejects it.
type Kind string

const (
	Earn   Kind = "earn"
	Spend  Kind = "spend"
	Adjust Kind = "adjust"
)

// Valid reports whether k is a kind a client may submit (earn or spend).
func (k Kind) Valid() bool { return k == Earn || k == Spend }

// Account is a member's wallet. Balance is a cached projection of the ledger
// (SUM of amounts), maintained atomically by the Store so reads are O(1).
type Account struct {
	AccountID string    `json:"account_id"`
	Name      string    `json:"name"`
	Balance   int64     `json:"balance"`
	Role      string    `json:"role"` // access-control role; values defined by package auth
	CreatedAt time.Time `json:"created_at"`
}

// Transaction is a single earn or spend submitted against an account. Points is
// always a positive magnitude (matching the assignment's wire format); the
// direction comes from Kind. The Store encodes this as a signed amount on write.
// Ref is the idempotency key: the same Ref must never be applied twice.
type Transaction struct {
	Ref        string    `json:"ref"`
	AccountID  string    `json:"account_id"`
	Kind       Kind      `json:"kind"`
	Points     int64     `json:"points"`
	OccurredAt time.Time `json:"occurred_at"`
}

// Outcome is the result of attempting to apply a transaction.
type Outcome string

const (
	OutcomeAccepted  Outcome = "accepted"
	OutcomeDuplicate Outcome = "duplicate"
	OutcomeRejected  Outcome = "rejected"
)

// Result reports what happened when applying a transaction, including the
// account balance after the attempt (unchanged on duplicate or rejected).
type Result struct {
	Outcome Outcome `json:"outcome"`
	Reason  string  `json:"reason"`
	Balance int64   `json:"balance"`
}

// AuditEntry is one line of the audit trail: every attempt — accepted,
// duplicate, or rejected — is recorded with a reason and timestamp. AccountID
// is the raw submitted string (not a resolved account) so attempts against
// unknown accounts are still logged.
type AuditEntry struct {
	Ref       string
	AccountID string
	Outcome   Outcome
	Reason    string
	At        time.Time
}

// Domain errors. Delivery layers (HTTP, CLI) map these to status codes or exit
// behaviour; the Store returns them to signal which invariant was hit.
var (
	ErrAccountNotFound   = errors.New("account not found")
	ErrAccountExists     = errors.New("account already exists")
	ErrDuplicateRef      = errors.New("duplicate transaction ref")
	ErrInsufficientPoints = errors.New("insufficient points")
	ErrInvalidKind       = errors.New("invalid transaction kind")
	ErrInvalidPoints     = errors.New("points must be positive")
	ErrInvalidAmount     = errors.New("amount must be non-zero")
	ErrInvalidRole       = errors.New("invalid role")
)

// Store is the persistence contract, defined here at the point of consumption so
// the domain owns it. Implementations MUST enforce these invariants atomically,
// within a single storage transaction:
//
//   - ref idempotency: a given ref (across earn, spend, and adjust — they share
//     one ref namespace) is applied at most once; re-submitting it yields
//     OutcomeDuplicate and leaves the balance unchanged.
//   - no negative balance: a spend or adjustment that would drop the balance
//     below zero is rejected with ErrInsufficientPoints.
//   - per-account serialization: concurrent applies to the same account keep
//     the balance correct.
//
// Every attempt (accepted, duplicate, or rejected) is recorded to the audit
// trail by the implementation.
type Store interface {
	CreateAccount(ctx context.Context, a Account) error
	GetAccount(ctx context.Context, id string) (Account, error)
	// UpdateAccount updates an account's mutable fields (currently just name;
	// account_id is the identity and balance is ledger-controlled). It returns
	// ErrAccountNotFound if no such account exists.
	UpdateAccount(ctx context.Context, accountID, name string) (Account, error)
	// SetAccountRole sets an account's access-control role (an admin operation).
	// Role values are defined by package auth ("member", "admin"). Returns
	// ErrAccountNotFound if the account does not exist, or ErrInvalidRole for an
	// unknown role.
	SetAccountRole(ctx context.Context, accountID, role string) (Account, error)
	ApplyTransaction(ctx context.Context, tx Transaction) (Result, error)
	// Adjust applies an admin balance change (amount may be negative) as an
	// 'adjust' ledger entry. It is keyed by ref for idempotency, just like
	// earn/spend, and is subject to no-negative-balance.
	Adjust(ctx context.Context, ref, accountID string, amount int64, reason string) (Result, error)
	Audit(ctx context.Context, e AuditEntry) error
}
