# Loyalty Points Wallet

A small backend service for a loyalty points wallet: member accounts that earn and
spend points, with safe handling of duplicate and concurrent submissions. Built in
Go with a SQLite database that persists across restarts.

> See `SOLUTION.md` for design rationale and trade-offs, and `CLAUDE.md` for the
> architecture and conventions.

## Demo

📹 **[Watch the walkthrough](https://drive.google.com/file/d/1ksGbIHUooEOpy9HnDhJ9T4m4HQ7V6rPG/view?usp=sharing)** — a voice-over tour of the architecture, key design decisions, and the wallet running end-to-end.

## Prerequisites

- **Go 1.26 or newer** (the version declared in `go.mod`).
- **No C compiler required.** The only third-party dependency is the pure-Go SQLite
  driver [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite), so everything
  builds with `CGO_ENABLED=0` — a single static binary, no system SQLite to install.

## Installation

Clone the repository and build:

```sh
git clone https://github.com/LordFoom/sanlam_take_home.git
cd sanlam_take_home
go build ./...
```

This compiles every package. The database file is created automatically on first
run; the schema is embedded in the binary and applied at startup, so there is no
separate migration step.

## Running the tests

```sh
go test ./...            # all packages
go test ./... -race      # with the race detector (used for the concurrency tests)
go test ./internal/wallet -run TestKindValid   # a single test
```

> Note: the race detector links a C runtime, so `-race` requires cgo and a C
> compiler — unlike the normal `CGO_ENABLED=0` build.

## Try it (one command)

The fastest way to see everything end-to-end:

```sh
./examples/demo.sh
```

It builds the binaries, starts a throwaway server, mints tokens, and runs a
scripted scenario — earn/spend, idempotent replay, access control (401/403),
insufficient points (422), admin adjustments, account creation, and reprocess-safe
batch ingestion — then tears down. A reference "test client" you can copy from.

## Running the service

The server signs and verifies tokens with a shared secret, so **`mint` and
`server` must use the same `-secret`**.

```sh
# 1. Mint tokens. `mint` provisions the account + role in the DB (creating the
#    account if needed) and prints a signed bearer token.
go run ./cmd/mint   -db wallet.db -secret demo-secret -account ops        -role admin
go run ./cmd/mint   -db wallet.db -secret demo-secret -account member-123 -role member -name Rina

# 2. Start the API.
go run ./cmd/server -db wallet.db -secret demo-secret -addr 127.0.0.1:8080
```

`server` flags: `-db` (database file), `-addr` (listen address — defaults to `:8080`;
`127.0.0.1:8080` keeps it local-only), `-secret` (or the `WALLET_SECRET` env var).

### Tokens & roles

Tokens are minted out-of-band and sent as `Authorization: Bearer <token>`. They are
HMAC-signed and **carry an expiry** — set at mint time with `mint -token-ttl`
(default 1 hour). A missing, invalid, or expired token is rejected with `401`. Two
roles:

- **member** — read/write their own account, update their own name.
- **admin** — any account, adjustments, account management, batch ingest.

## Batch ingestion (CSV)

CSV header: `ref,account_id,kind,points,occurred_at`. Reprocessing the same file is
safe — already-applied refs are reported as duplicates and never double-counted.

```sh
# Via the CLI (file or stdin):
go run ./cmd/ingest -db wallet.db -file transactions.csv
cat transactions.csv | go run ./cmd/ingest -db wallet.db

# Via the admin endpoint (same core logic):
curl -X POST -H "Authorization: Bearer $ADMIN" \
  --data-binary @transactions.csv  http://127.0.0.1:8080/admin/ingest
```

Both print a summary:

```json
{ "processed": 2, "accepted": 2, "rejected": 0, "duplicates": 0 }
```

## API reference and example requests

All endpoints require `Authorization: Bearer <token>`.

| Method | Path | Who | Body |
|---|---|---|---|
| POST | `/accounts` | admin | `{account_id, name, role?}` |
| GET | `/accounts/{id}` | owner / admin | — |
| PATCH | `/accounts/{id}` | owner / admin | `{name}` |
| PUT | `/accounts/{id}/role` | admin | `{role}` |
| POST | `/accounts/{id}/transactions` | owner / admin | `{ref, kind, points, occurred_at?}` |
| POST | `/accounts/{id}/adjustments` | admin | `{ref, amount, reason?}` |
| POST | `/admin/ingest` | admin | CSV body |

`transactions` carry a positive `points` magnitude, with `kind` giving the direction
(earn/spend). `adjustments` take a **signed** `amount` (may be negative) and are
**admin-only** — a member cannot adjust even their own balance. Every operation is
ref-idempotent: a repeated `ref` is a no-op `duplicate`.

Status codes: `200` ok (including the idempotent duplicate), `201` created, `400`
bad request, `401` unauthorized, `403` forbidden, `404` not found, `409` conflict
(account exists), `422` insufficient points.

### Example session

```sh
ADMIN=$(go run ./cmd/mint  -secret demo-secret -account ops        -role admin)
MEMBER=$(go run ./cmd/mint -secret demo-secret -account member-123 -role member -name Rina)
BASE=http://127.0.0.1:8080

# Member reads own balance
curl -H "Authorization: Bearer $MEMBER" $BASE/accounts/member-123
# {"account_id":"member-123","name":"Rina","balance":0,"role":"member","created_at":"…"}

# Member earns 150
curl -X POST -H "Authorization: Bearer $MEMBER" \
  -d '{"ref":"tx-1","kind":"earn","points":150}' $BASE/accounts/member-123/transactions
# {"outcome":"accepted","reason":"applied","balance":150}

# Same ref again -> idempotent, not double-counted
curl -X POST -H "Authorization: Bearer $MEMBER" \
  -d '{"ref":"tx-1","kind":"earn","points":150}' $BASE/accounts/member-123/transactions
# {"outcome":"duplicate","reason":"ref already applied","balance":150}

# Spend beyond balance -> 422
curl -i -X POST -H "Authorization: Bearer $MEMBER" \
  -d '{"ref":"tx-2","kind":"spend","points":999}' $BASE/accounts/member-123/transactions
# HTTP/1.1 422 Unprocessable Entity -> {"error":"insufficient points"}

# A member cannot read another account -> 403
curl -i -H "Authorization: Bearer $MEMBER" $BASE/accounts/ops

# Admin adjusts a balance (signed amount)
curl -X POST -H "Authorization: Bearer $ADMIN" \
  -d '{"ref":"adj-1","amount":-20,"reason":"correction"}' $BASE/accounts/member-123/adjustments
# {"outcome":"accepted","reason":"correction","balance":130}

# Admin creates an account
curl -X POST -H "Authorization: Bearer $ADMIN" \
  -d '{"account_id":"member-456","name":"Sam"}' $BASE/accounts
# 201 {"account_id":"member-456","name":"Sam","balance":0,"role":"member","created_at":"…"}
```

## Project layout

```
cmd/
  server/        HTTP API server
  ingest/        CSV ingest CLI
  mint/          token issuer (provisions role in the DB, prints a signed token)
internal/
  wallet/        domain types + the Store interface (no DB import)
  store/sqlite/  SQLite implementation of wallet.Store
  auth/          HMAC bearer tokens + role authorization
  httpapi/       HTTP handlers + auth middleware
  ingest/        CSV parse/apply + summary
migrations/      embedded SQL schema (applied at startup)
```

## AI-assisted workflow

This project was built with Claude Code (Opus), design-first and incrementally —
each layer discussed, implemented, tested, and committed before the next.
[`prompt_log.md`](prompt_log.md) is a chronological log of the prompts used (what was
asked, and what each led to); `SOLUTION.md` §12 summarises the workflow and the
decisions that were accepted, edited, or reversed.
