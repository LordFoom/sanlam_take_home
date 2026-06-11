package wallet

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestKindValid(t *testing.T) {
	cases := []struct {
		k    Kind
		want bool
	}{
		{Earn, true},
		{Spend, true},
		{Adjust, false}, // a real ledger kind, but not client-submittable
		{Kind("topup"), false},
		{Kind(""), false},
	}
	for _, c := range cases {
		if got := c.k.Valid(); got != c.want {
			t.Errorf("Kind(%q).Valid() = %v, want %v", string(c.k), got, c.want)
		}
	}
}

// TestTransactionWireFormat pins our struct tags to the assignment's exact
// example transaction JSON, so the on-the-wire contract can't silently drift.
func TestTransactionWireFormat(t *testing.T) {
	const spec = `{"ref":"tx-001","account_id":"member-123","kind":"earn","points":150,"occurred_at":"2024-06-01T10:00:00Z"}`

	var tx Transaction
	if err := json.Unmarshal([]byte(spec), &tx); err != nil {
		t.Fatalf("unmarshal spec transaction: %v", err)
	}
	if tx.Ref != "tx-001" || tx.AccountID != "member-123" || tx.Kind != Earn || tx.Points != 150 {
		t.Fatalf("decoded transaction mismatch: %+v", tx)
	}
	if want := time.Date(2024, 6, 1, 10, 0, 0, 0, time.UTC); !tx.OccurredAt.Equal(want) {
		t.Errorf("occurred_at = %v, want %v", tx.OccurredAt, want)
	}

	out, err := json.Marshal(tx)
	if err != nil {
		t.Fatalf("marshal transaction: %v", err)
	}
	for _, key := range []string{`"ref"`, `"account_id"`, `"kind"`, `"points"`, `"occurred_at"`} {
		if !strings.Contains(string(out), key) {
			t.Errorf("marshalled JSON missing expected key %s: %s", key, out)
		}
	}
}

// TestAccountWireFormat confirms the spec's minimal account input decodes.
func TestAccountWireFormat(t *testing.T) {
	const spec = `{"account_id":"member-123","name":"Rina"}`

	var a Account
	if err := json.Unmarshal([]byte(spec), &a); err != nil {
		t.Fatalf("unmarshal spec account: %v", err)
	}
	if a.AccountID != "member-123" || a.Name != "Rina" {
		t.Fatalf("decoded account mismatch: %+v", a)
	}
	if a.Balance != 0 {
		t.Errorf("new account balance = %d, want 0", a.Balance)
	}
}
