// Package sqlite implements wallet.Store on top of SQLite, using the pure-Go
// modernc.org/sqlite driver (CGO_ENABLED=0, so a single static binary with no C
// toolchain). It is the only place in the codebase that touches a database; the
// rest of the app depends on the wallet.Store interface, keeping the engine
// swappable.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"LordFoom/points-wallet/migrations"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// Store is a SQLite-backed implementation of wallet.Store.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens (creating if absent) the SQLite database at path, configures it for
// safe concurrent use, applies any pending migrations, and returns a ready Store.
func Open(path string) (*Store, error) {
	// Connection settings carried on the DSN as pragmas:
	//   busy_timeout(5000) - wait up to 5s for the write lock instead of failing
	//                        with SQLITE_BUSY when another write is in flight.
	//   journal_mode(WAL)  - readers don't block the single writer.
	//   foreign_keys(ON)   - enforce transactions.account_id_fk -> accounts.id.
	//   _txlock=immediate  - BeginTx grabs the write lock up front, so the
	//                        read-modify-write in ApplyTransaction can't deadlock
	//                        against a concurrent writer mid-transaction.
	dsn := fmt.Sprintf(
		"file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_txlock=immediate",
		path,
	)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{db: db, now: func() time.Time { return time.Now().UTC() }}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Close releases the underlying database handle.
func (s *Store) Close() error { return s.db.Close() }

// migrate applies every embedded migration whose version has not yet been
// recorded, in filename order, each within its own transaction. A migration's
// version is the leading integer of its filename (e.g. "0001_init.sql" -> 1).
func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("ensure schema_migrations: %w", err)
	}

	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	for _, name := range names {
		version, err := versionOf(name)
		if err != nil {
			return err
		}

		var applied int
		err = s.db.QueryRowContext(ctx, `SELECT 1 FROM schema_migrations WHERE version = ?`, version).Scan(&applied)
		if err == nil {
			continue // already applied
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}

		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`,
			version, s.now().Format(time.RFC3339Nano),
		); err != nil {
			tx.Rollback()
			return fmt.Errorf("record %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit %s: %w", name, err)
		}
	}
	return nil
}

// versionOf extracts the leading integer version from a migration filename such
// as "0001_init.sql".
func versionOf(filename string) (int, error) {
	base := filename
	if i := strings.IndexAny(base, "_."); i >= 0 {
		base = base[:i]
	}
	v, err := strconv.Atoi(base)
	if err != nil {
		return 0, fmt.Errorf("migration %q: cannot parse version prefix: %w", filename, err)
	}
	return v, nil
}
