package sqlite

import (
	"path/filepath"
	"testing"
)

// TestOpenAppliesSchema verifies a fresh database gets the full schema and the
// migration is recorded exactly once.
func TestOpenAppliesSchema(t *testing.T) {
	st := openTemp(t)

	for _, table := range []string{"accounts", "transactions", "audit_log", "schema_migrations"} {
		var name string
		err := st.db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table,
		).Scan(&name)
		if err != nil {
			t.Errorf("expected table %q to exist: %v", table, err)
		}
	}

	var applied int
	if err := st.db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if applied != 1 {
		t.Errorf("applied migrations = %d, want 1", applied)
	}
}

// TestMigrateIsIdempotent verifies that re-opening an existing database does not
// re-apply (or error on) migrations already recorded.
func TestMigrateIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.db")

	st1, err := Open(path)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	st1.Close()

	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()

	var applied int
	if err := st2.db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if applied != 1 {
		t.Errorf("after reopen, applied migrations = %d, want 1", applied)
	}
}

// openTemp opens a Store backed by a throwaway database file that is cleaned up
// when the test ends.
func openTemp(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "wallet.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}
