package ingest

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"LordFoom/points-wallet/internal/store/sqlite"
	"LordFoom/points-wallet/internal/wallet"
)

const header = "ref,account_id,kind,points,occurred_at\n"

func newStore(t *testing.T) *sqlite.Store {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "wallet.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func mustCreate(t *testing.T, st *sqlite.Store, id string) {
	t.Helper()
	if err := st.CreateAccount(context.Background(), wallet.Account{AccountID: id, Name: id}); err != nil {
		t.Fatalf("create %q: %v", id, err)
	}
}

// recordingApplier is a fake Applier that accepts every transaction and records
// the audit entries ingest writes for parse-failure rows — letting us assert that
// behaviour without a database.
type recordingApplier struct {
	audits []wallet.AuditEntry
}

func (r *recordingApplier) ApplyTransaction(_ context.Context, tx wallet.Transaction) (wallet.Result, error) {
	return wallet.Result{Outcome: wallet.OutcomeAccepted, Balance: tx.Points}, nil
}

func (r *recordingApplier) Audit(_ context.Context, e wallet.AuditEntry) error {
	r.audits = append(r.audits, e)
	return nil
}

func TestProcessHappyPath(t *testing.T) {
	st := newStore(t)
	mustCreate(t, st, "member-123")

	csv := header +
		"tx-1,member-123,earn,150,2024-06-01T10:00:00Z\n" +
		"tx-2,member-123,spend,50,2024-06-01T11:00:00Z\n"

	sum, err := Process(context.Background(), strings.NewReader(csv), st)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if (sum != Summary{Processed: 2, Accepted: 2}) {
		t.Errorf("summary = %+v, want {2 2 0 0}", sum)
	}
	if a, _ := st.GetAccount(context.Background(), "member-123"); a.Balance != 100 {
		t.Errorf("balance = %d, want 100", a.Balance)
	}
}

func TestProcessReprocessIsIdempotent(t *testing.T) {
	st := newStore(t)
	mustCreate(t, st, "member-123")
	csv := header +
		"tx-1,member-123,earn,150,2024-06-01T10:00:00Z\n" +
		"tx-2,member-123,spend,50,2024-06-01T11:00:00Z\n"

	if _, err := Process(context.Background(), strings.NewReader(csv), st); err != nil {
		t.Fatalf("first run: %v", err)
	}
	sum, err := Process(context.Background(), strings.NewReader(csv), st)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if (sum != Summary{Processed: 2, Duplicates: 2}) {
		t.Errorf("reprocess summary = %+v, want {2 0 0 2}", sum)
	}
	if a, _ := st.GetAccount(context.Background(), "member-123"); a.Balance != 100 {
		t.Errorf("balance after reprocess = %d, want 100 (unchanged)", a.Balance)
	}
}

func TestProcessRejections(t *testing.T) {
	st := newStore(t)
	mustCreate(t, st, "member-123")

	csv := header +
		"tx-1,member-123,earn,100,2024-06-01T10:00:00Z\n" + // accepted
		"tx-2,member-123,spend,500,2024-06-01T11:00:00Z\n" + // rejected: insufficient
		"tx-3,ghost,earn,10,2024-06-01T11:00:00Z\n" // rejected: unknown account

	sum, err := Process(context.Background(), strings.NewReader(csv), st)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if (sum != Summary{Processed: 3, Accepted: 1, Rejected: 2}) {
		t.Errorf("summary = %+v, want {3 1 2 0}", sum)
	}
}

func TestProcessMalformedRowsAreCountedAndAudited(t *testing.T) {
	app := &recordingApplier{}

	csv := header +
		"tx-1,member-123,earn,notanumber,2024-06-01T10:00:00Z\n" + // bad points
		",member-123,earn,10,2024-06-01T10:00:00Z\n" + // missing ref
		"tx-3,member-123,earn,10,not-a-time\n" + // bad timestamp
		"tx-4,member-123,earn,25,2024-06-01T10:00:00Z\n" // valid -> accepted by fake

	sum, err := Process(context.Background(), strings.NewReader(csv), app)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if (sum != Summary{Processed: 4, Accepted: 1, Rejected: 3}) {
		t.Errorf("summary = %+v, want {4 1 3 0}", sum)
	}
	// The three parse-failure rows must each be in the audit trail.
	if len(app.audits) != 3 {
		t.Fatalf("audited %d rows, want 3", len(app.audits))
	}
	for _, e := range app.audits {
		if e.Outcome != wallet.OutcomeRejected || e.Reason == "" {
			t.Errorf("audit entry = %+v, want rejected with a reason", e)
		}
	}
}

func TestProcessBadHeader(t *testing.T) {
	st := newStore(t)
	csv := "ref,account_id,kind,points\n" + // missing occurred_at
		"tx-1,member-123,earn,10\n"
	if _, err := Process(context.Background(), strings.NewReader(csv), st); err == nil {
		t.Fatal("expected error for missing required column")
	}
}
