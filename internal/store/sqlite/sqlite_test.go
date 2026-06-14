package sqlite

import (
	"io/fs"
	"path/filepath"
	"testing"

	"LordFoom/points-wallet/migrations"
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
	if want := migrationCount(t); applied != want {
		t.Errorf("applied migrations = %d, want %d", applied, want)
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
	if want := migrationCount(t); applied != want {
		t.Errorf("after reopen, applied migrations = %d, want %d", applied, want)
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

// migrationCount returns how many *.sql migrations are embedded, so the migration
// tests stay correct as migrations are added.
func migrationCount(t *testing.T) int {
	t.Helper()
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	return len(names)
}
