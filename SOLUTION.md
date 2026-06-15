# SOLUTION

Design notes and trade-offs for the loyalty points wallet.

> **Status:** complete. Built end-to-end — domain + `Store` interface, the SQLite
> store (idempotency, no-negative-balance, concurrency), access control, HTTP API,
> CSV ingestion, the `server`/`ingest`/`mint` binaries, and a curl reference client
> (`examples/demo.sh`). `go test ./... -race` passes.

## 1. Guiding principles

- **Stdlib-first.** The whole service is the Go standard library plus one
  third-party module (the SQLite driver). No ORM, migration framework, JWT, or
  assertion/mock library.
- **The invariants are the product.** Idempotency, no-negative-balance, and
  concurrency safety are enforced inside one database transaction and made visible
  in the code and tests.
- **Swappable storage.** Everything depends on the `wallet.Store` interface; the
  engine (SQLite today, Postgres tomorrow) is an implementation detail.

## 2. Tech stack & dependency policy

Go 1.26; SQLite via the pure-Go driver `modernc.org/sqlite`. Standard library does
the rest: `net/http` (1.22 method routing), `database/sql`, `encoding/json`,
`encoding/csv`, `embed`, `crypto/hmac`+`sha256` (tokens), `testing`+`httptest`.

**Trade-off — `modernc` (pure Go) vs `mattn/go-sqlite3` (cgo).** modernc pulls in
more *transitive* modules but needs no C toolchain, so the project builds with
`CGO_ENABLED=0` into a single static binary and `go run` works on a clean machine.
We weighted "clone and run with zero setup" over a smaller module graph.

## 3. Architecture

```
cmd/                  server, ingest, mint binaries
internal/
  wallet/             domain types + Store interface (no DB import)
  store/sqlite/       the only package that touches a database
  auth/               tokens + authorization
  httpapi/            HTTP handlers + auth middleware
  ingest/             CSV parse/apply + summary
migrations/           embedded SQL, applied at startup
```

`wallet` defines the `Store` interface at the point of consumption and imports no
database package — that is what keeps the engine swappable and the domain testable
without a database. Every SQLite-specific concern (`?` placeholders, driver error
codes, TEXT/RFC3339 timestamps) is sealed inside `internal/store/sqlite` and
translated to domain types/errors at the boundary, so nothing upstream couples to
SQLite.

**Trade-off — swappable means a second implementation, not shared SQL.** We avoid
portable cross-dialect SQL (which forces lowest-common-denominator queries or a
query builder/ORM). A Postgres store is a new package behind the same interface:
`$N` placeholders, its own error mapping, native `timestamptz`, its own migrations.

## 4. Data model

See `migrations/0001_init.sql`.

- **Surrogate `id` PK on every table.** Natural keys (`account_id`, `ref`) are
  `UNIQUE NOT NULL`; foreign keys reference the surrogate `id`.
- **Materialized balance.** `transactions` is an append-only ledger and the source
  of truth; `accounts.balance` is a cached projection updated atomically on every
  write. Defining invariant: **`accounts.balance == SUM(amount)` per account**.
- **Signed `amount`** (single-entry idiom): earn `> 0`, spend `< 0`, with a CHECK
  keeping the sign consistent with `kind`. Adjustments are `kind = 'adjust'` ledger
  rows, so they are part of the ledger and the invariant still holds.
- **Covering index** `(account_id_fk, amount)` makes `SUM(amount)` an index-only scan.
- **`audit_log`** stores the raw `account_id` *string* (not an FK) so attempts
  against non-existent accounts are still recorded.

**Trade-off — materialized balance vs deriving `SUM(amount)` on read.** The cache
gives O(1) reads and lets the no-negative check and balance update commit together.
The cost is drift risk if a bug updated one without the other — bounded because the
ledger is the source of truth and the balance is reconstructable (reconcile).

**Trade-off — single-entry signed `amount` vs double-entry.** Simple and correct
for one account; we forgo double-entry rigor (contra-accounts, debits/credits) that
a multi-account financial ledger would need but this exercise does not.

## 5. Core invariants and enforcement

Earn, spend, and adjust all go through one shared atomic routine (`applyLedger`):

- **Idempotency on `ref`.** `UNIQUE(ref)` plus an existence check inside the
  write-locked transaction. A repeated `ref` (including reprocessing a whole CSV) is
  a no-op `duplicate`, never double-counted. earn/spend/adjust share one `ref`
  namespace, so one constraint covers all three.
- **No negative balance.** The new balance is computed and checked *inside* the
  transaction; anything that would go below zero is rejected and rolled back.
- **Atomic balance.** Ledger insert and balance update commit together, so the
  invariant is never left half-applied.

**Trade-off — store-level validation, no service layer.** The store validates input
shape (kind, points) and returns clean domain errors, keeping the layer count low.
A larger system would lift validation into a dedicated service/use-case layer.

## 6. Concurrency & durability

Updating a balance is a read-modify-write (read → check → write), the textbook
*lost-update* race. We close it by running the entire read-modify-write inside one
`BEGIN IMMEDIATE` transaction (`_txlock=immediate`), which takes the write lock
*before* the first read — so no writer can interleave between our read and write,
and there is no read→write lock upgrade to deadlock or surface `SQLITE_BUSY`
(`busy_timeout(5000)` makes a contender wait its turn). Proven under `-race`: 50
goroutines over-spending a fixed balance accept exactly the affordable count, and
the balance never goes negative. State lives in a WAL-mode SQLite file and survives
restarts; the schema re-applies idempotently on startup.

**Trade-off — SQLite serializes writers globally.** It would be easy to claim
concurrency safety for free (SQLite allows one writer at a time), but we don't rely
on that — the correctness argument above is explicit, and it is the *same*
pessimistic pattern one writes on Postgres (`SELECT … FOR UPDATE`, then the
conditional update), so the logic ports unchanged. The real limitation is
**throughput, not correctness**: SQLite's lock is global, so writers to *different*
accounts also serialize, where Postgres row locks would run them in parallel. A
scaling ceiling we accept for a local single-process service, not a safety gap.

**Trade-off — audit durability.** Accepted entries are audited *inside* the
transaction (atomic with the ledger). Rejected/duplicate entries are audited as a
best-effort write after rollback, so the primary outcome never fails on an audit
error — at the cost that a crash in the gap could drop a rejection record.
Acceptable for an audit trail, not for the ledger.

## 7. Migrations

A ~45-line forward-only runner embeds `migrations/*.sql`, records applied versions
in `schema_migrations`, and applies pending ones at startup.

**Trade-off — hand-rolled vs goose/golang-migrate.** Hand-rolling keeps
dependencies at zero and the logic fully understood, fitting a single-process,
local-SQLite take-home. It omits rollbacks, checksum drift-detection, start-up
locking across replicas, and per-dialect support. The upgrade trigger is the
*combination* of Postgres + multiple replicas + multiple developers; then we adopt
goose — a contained change, since migrations sit behind the store package, not the
`Store` interface.

## 8. Access control

- **HMAC-signed stateless tokens.** Shape:
  `base64url("<role>:<account_id>:<exp>") + "." + hex(HMAC-SHA256(payload, secret))`.
  `exp` is an absolute expiry (Unix seconds). Verify recomputes the HMAC with the
  server secret, compares in constant time, then rejects expired tokens
  (`ErrTokenExpired`, distinct from `ErrInvalidToken`). TTL is set at mint, no
  session store.
- **Issued out-of-band** (mint command / admin action) — no login/password flow.
- **Roles stored in the DB** (`accounts.role`, migration `0002`) so maintainers can
  audit who is an admin; the token is a signed snapshot read at mint time.
- **Roles:** `member` (read/write own account, update own name); `admin` (any
  account, adjustments, account management, batch ingest).
- **One authorization seam:** every decision goes through
  `Authorizer.Can(principal, action, accountID)`, code-based for now. Ownership
  ("member acts on own account") is an attribute check inside `Can`.

**Trade-off — stateless tokens can't be revoked individually.** No per-token
revocation without rotating the secret (invalidates all) or a denylist; bounded by
expiry. Static/DB-backed tokens would be revocable at the cost of storage + a lookup.

**Trade-off — `role` on `accounts` vs a separate principals table.** A column is the
simplest auditable model but conflates wallet with identity (an admin needs an
account row). A `principals`/`users` table is the cleaner split if identities
outgrow wallets.

**Extensibility — full RBAC is additive.** Authorization is behind `Authorizer` and
the role is a stable stored value, so DB-backed RBAC means adding `permissions` +
`role_permissions` and a `dbAuthorizer`, then swapping which authorizer `main`
constructs — no call-site changes, no column migration.

## 9. Batch ingestion

A shared `internal/ingest` package parses CSV and applies each row through the same
`wallet.Store` the HTTP handlers use, producing a summary (processed / accepted /
rejected / duplicates) backed by the audit trail. Exposed two ways: a `cmd/ingest`
CLI (the demo path — reprocessing a file visibly yields duplicates with no balance
change) and an admin-only `POST /admin/transactions:batch` endpoint.

**Trade-off — dual adapter.** A little more surface than picking one, but the core
is shared and each adapter is thin: the CLI makes idempotency easy to demonstrate;
the endpoint keeps bulk loading inside the access model.

## 10. Testing strategy

A mix of unit and integration tests, split by what each layer needs:

- **Unit tests** for pure logic with no database dependency: `wallet` (types, JSON
  wire format) and `auth` (token issue/verify/expiry, the authorization matrix).
- **Integration tests against real SQLite** (`t.TempDir()`) for everything that
  rests on the invariants: the `store/sqlite` layer, the `httpapi` handlers (driven
  through stdlib `httptest` against a real store, end-to-end), and most of `ingest`.
  Real SQLite is in-process and needs no Docker, so these run in milliseconds.
- **Concurrency tests under `-race`** for the safety properties (e.g. concurrent
  over-spend accepts exactly the affordable count and never goes negative).
- A reusable **`assertReconciled`** helper (`balance == SUM(amount)`), used only in
  balance-changing tests and never in the runtime hot path.
- **Hand-written fakes** only where a real DB adds nothing — e.g. `ingest`'s
  malformed-row test uses a fake Applier to assert audit behaviour. No mocking
  framework; the small interfaces make fakes trivial.

## 11. Trade-offs at a glance

| Decision | We gain | We give up |
|---|---|---|
| SQLite (not Postgres) | zero-setup local runs, durability in one file | cross-account write parallelism — global write lock (throughput, not correctness) |
| `modernc` (pure Go) | no C toolchain, static binary | more transitive modules |
| Materialized balance | O(1) reads, atomic no-negative check | drift risk (mitigated by reconcile) |
| Signed single-entry `amount` | simple, correct for one account | double-entry rigor |
| Hand-rolled migrations | zero deps, fully understood | rollbacks, checksums, locking, dialects |
| Store-level validation | fewer layers | validation co-located with persistence |
| Stateless HMAC tokens | no session store | per-token revocation |
| `role` on `accounts` | simple, auditable | conflates wallet with identity |
| Best-effort reject audit | primary op never fails on audit | a crash could drop a rejection record |

## 12. AI-assisted workflow

Built with Claude Code (Opus) as a pair, **design-first and incrementally**: each
layer was discussed, implemented, tested, reviewed, and committed before the next.
Representative prompts are in `prompt_examples.md`. The collaboration was
interrogative rather than generative — many decisions came from challenging a first
proposal. What was accepted, edited, or reversed, and why:

- **`delta` → `amount`** after questioning the idiomatic ledger term; signed
  `amount` once we established this is a single-entry ledger.
- **Surrogate ids with FKs to surrogate ids**, over natural-key FKs, after weighing
  ergonomics.
- **Kept the hand-rolled migration runner** over goose, after mapping when a real
  tool earns its keep.
- **Added token expiry** and moved roles to **DB-as-truth**, driven by "how do we
  know from the DB who is an admin?".
- **Chose the `Authorizer` interface** over RBAC tables, recognising the rules are
  ownership-scoped (which RBAC models poorly) while keeping full RBAC additive.
- **Minimal dependencies** as a standing constraint shaping the whole stack.

## 13. Future work

- Postgres store behind `wallet.Store`.
- A `reconcile` routine/command and optional startup consistency check.
- Adopt goose and DB-backed RBAC if the deployment grows (multi-replica,
  multi-developer, Postgres).
