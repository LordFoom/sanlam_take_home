# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project status

This is a **take-home assignment**, being built incrementally. Present so far:
`go.mod` (module `LordFoom/points-wallet`, Go 1.26), the data model in
`migrations/0001_init.sql`, and the domain types in `internal/wallet`. The store,
auth, HTTP, and ingest layers are still to come. Update the build/run command
section as those land.

## Dependency policy & stack

**Stdlib-first: use the standard library wherever it does the job; add a
third-party package only when stdlib genuinely won't, and justify it.** The whole
service is stdlib except one unavoidable dependency:

- DB driver: `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0` — single static binary,
  no C toolchain). The only third-party module.
- Everything else is stdlib: `net/http` (1.22 method routing), `database/sql` with
  hand-written SQL (**no ORM** — keeps the atomic transaction logic explicit),
  `encoding/json`, `encoding/csv`, `embed` (+ a tiny home-grown migration runner,
  **no migration library**), `crypto/hmac`+`crypto/sha256`+`encoding/base64` for
  HMAC-signed tokens (**no JWT library**), and `testing`+`net/http/httptest`+
  hand-written `Store` fakes (**no testify/gomock**).

## What to build

A **loyalty points wallet** backend service in **Go**, backed by a relational database
with durable persistence (SQLite for local dev is recommended; PostgreSQL is acceptable).
API design, endpoints, data model, and structure are all open decisions.

The three tasks:

1. **Wallet service** — create/manage member accounts; record `earn`/`spend` operations;
   track current balance per account.
2. **Access control** — at least `member` and `admin` roles. Members read their own
   balance and submit their own earn/spend; admins view any account and apply adjustments.
   Token/credential scheme is open (static, signed, etc.) but must be documented.
3. **Batch ingestion** — ingest transactions from CSV, produce a summary (rows processed /
   accepted / rejected / duplicates), and write an audit trail of each attempt with reason +
   timestamp (file, console, or table).

   **Approach: shared package + dual adapter.** Put parse → validate → apply in a single
   `internal/ingest` package that drives the same `wallet.Store` the HTTP handlers use, so the
   graded invariants (ref-idempotency, no-negative-balance, per-account serialization, audit
   trail) live in one place. Expose it two thin ways:
   - `cmd/ingest` CLI — the primary local/demo path; re-running the same file shows duplicates
     rejected and balances unchanged, which is the cleanest way to demonstrate idempotency +
     concurrency safety on video.
   - admin-only `POST /admin/transactions:batch` — calls the same package, exercising the Task 2
     role check so bulk loading respects the access model rather than sidestepping it via shell access.

   The interface is a delivery detail; the invariants are the product.

## Non-negotiable invariants

These are the heart of the exercise — get them right and make them visible in the code:

- **Idempotency on `ref`** — a transaction `ref` must be counted at most once. Resubmitting
  the same `ref` (including re-running a whole CSV file) must not double-apply. Enforce at
  the DB level (unique constraint on `ref`), not just in application logic.
- **No negative balance** — reject any `spend` that would drive the balance below zero.
- **Concurrency safety** — overlapping requests against the same account must keep the
  balance correct. Serialize per-account mutations (e.g. DB transaction with row locking /
  `SELECT ... FOR UPDATE`, or a transaction with appropriate isolation). Note SQLite
  serializes writes globally, which sidesteps but also constrains this.
- **Durability** — state survives process restarts (it lives in the DB, not in memory).

## Data model (see `migrations/0001_init.sql`)

Key decisions, so future changes stay consistent:

- **Surrogate `id` PK on every table**; natural keys (`account_id`, `ref`) are
  `UNIQUE NOT NULL`; foreign keys reference the surrogate `id`.
- **Materialized balance.** `transactions` is an append-only ledger (the source of
  truth); `accounts.balance` is a cached projection kept in sync atomically per
  write. Invariant: **`accounts.balance == SUM(transactions.amount)` per account** —
  O(1) reads, reconstructable from the ledger for recovery.
- **Signed `amount`** (single-entry idiom): `earn > 0`, `spend < 0`. A CHECK keeps
  the sign consistent with `kind` so a replay is unambiguous. Admin adjustments are
  `kind = 'adjust'` ledger rows (also `ref`-idempotent), so the balance invariant
  still holds — they are NOT a side mutation.
- **Covering index** `(account_id_fk, amount)` makes reconciliation an index-only scan.
- **`audit_log`** stores the raw `account_id` *string* (no FK) so attempts against
  non-existent accounts are still logged.

Wire formats (from the spec):

- Account: `{ "account_id": "member-123", "name": "Rina" }`
- Transaction: `{ "ref": "tx-001", "account_id": "member-123", "kind": "earn"|"spend", "points": 150, "occurred_at": "2024-06-01T10:00:00Z" }` — note the wire uses positive `points` + `kind`; the signed `amount` is a storage encoding.
- CSV header: `ref,account_id,kind,points,occurred_at`

## Deliverables

- `README.md` — local run instructions plus example requests/responses for each endpoint/interface.
- `SOLUTION.md` — design and trade-offs in plain language, **including a section on the AI
  prompts/workflows used** (what was asked, what was accepted/edited, and why). This AI-workflow
  section is explicitly required by the spec.

## Suggested commands (once the Go module exists)

```
go build ./...
go test ./...
go test ./path/to/pkg -run TestName   # single test
go run .                              # run the service
```
