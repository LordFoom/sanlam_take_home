#!/usr/bin/env bash
#
# examples/demo.sh — end-to-end walkthrough of the wallet API using curl.
#
# A reference "test client": it builds the binaries, spins up a throwaway
# database + server, mints tokens, and runs a scripted scenario that exercises
# every endpoint and access rule, then tears everything down. It doubles as a
# manual smoke test. Copy/adapt the curl calls for your own integration.
#
# Override defaults via env, e.g.  ADDR=127.0.0.1:9000 ./examples/demo.sh
set -euo pipefail

cd "$(dirname "$0")/.."   # repo root

SECRET="${SECRET:-demo-secret}"
ADDR="${ADDR:-127.0.0.1:8080}"
BASE="http://$ADDR"
DB="$(mktemp -d)/wallet.db"

echo "▶ building server + mint…"
go build -o /tmp/wallet-server ./cmd/server
go build -o /tmp/wallet-mint   ./cmd/mint

echo "▶ minting tokens (also provisions the accounts + roles in the DB)…"
ADMIN=$(/tmp/wallet-mint  -db "$DB" -secret "$SECRET" -account ops        -role admin)
MEMBER=$(/tmp/wallet-mint -db "$DB" -secret "$SECRET" -account member-123 -role member -name Rina)

echo "▶ starting server on $ADDR…"
/tmp/wallet-server -db "$DB" -secret "$SECRET" -addr "$ADDR" >/tmp/wallet-demo.log 2>&1 &
SRV=$!
trap 'kill "$SRV" 2>/dev/null || true' EXIT
for _ in $(seq 1 30); do
  if curl -sf -H "Authorization: Bearer $MEMBER" "$BASE/accounts/member-123" >/dev/null 2>&1; then break; fi
  sleep 0.2
done

hr()   { printf '\n\033[1m— %s —\033[0m\n' "$1"; }
# show: METHOD PATH TOKEN [JSON]  — prints the request and the JSON response
show() {
  local m=$1 p=$2 t=$3 d=${4:-}
  printf '→ %s %s\n  ' "$m" "$p"
  if [ -n "$d" ]; then
    curl -s -X "$m" -H "Authorization: Bearer $t" -d "$d" "$BASE$p"
  else
    curl -s -X "$m" -H "Authorization: Bearer $t" "$BASE$p"
  fi
  printf '\n'
}
# status: METHOD PATH [TOKEN] [JSON]  — prints just the HTTP status code
status() {
  local m=$1 p=$2 t=${3:-} d=${4:-} auth=()
  [ -n "$t" ] && auth=(-H "Authorization: Bearer $t")
  printf '→ %s %s → HTTP ' "$m" "$p"
  if [ -n "$d" ]; then
    curl -s -o /dev/null -w '%{http_code}\n' -X "$m" "${auth[@]}" -d "$d" "$BASE$p"
  else
    curl -s -o /dev/null -w '%{http_code}\n' -X "$m" "${auth[@]}" "$BASE$p"
  fi
}

hr "member reads own balance"
show GET /accounts/member-123 "$MEMBER"

hr "member earns 150"
show POST /accounts/member-123/transactions "$MEMBER" '{"ref":"tx-1","kind":"earn","points":150}'

hr "same ref again is idempotent — not double-counted"
show POST /accounts/member-123/transactions "$MEMBER" '{"ref":"tx-1","kind":"earn","points":150}'

hr "member spends 50"
show POST /accounts/member-123/transactions "$MEMBER" '{"ref":"tx-2","kind":"spend","points":50}'

hr "spend beyond balance is rejected (422)"
status POST /accounts/member-123/transactions "$MEMBER" '{"ref":"tx-3","kind":"spend","points":9999}'

hr "member cannot read another account (403)"
status GET /accounts/ops "$MEMBER"

hr "request without a token (401)"
status GET /accounts/member-123 ""

hr "member cannot adjust their own balance (403) — adjustments are admin-only"
status POST /accounts/member-123/adjustments "$MEMBER" '{"ref":"x1","amount":10}'

hr "admin applies an adjustment (-30)"
show POST /accounts/member-123/adjustments "$ADMIN" '{"ref":"adj-1","amount":-30,"reason":"correction"}'

hr "admin creates an account"
show POST /accounts "$ADMIN" '{"account_id":"member-456","name":"Sam"}'

hr "admin batch-ingests a CSV"
printf '→ POST /admin/ingest\n  '
curl -s -X POST -H "Authorization: Bearer $ADMIN" --data-binary @examples/transactions.csv "$BASE/admin/ingest"; printf '\n'

hr "re-ingesting the same CSV → all duplicates (reprocess-safe)"
printf '→ POST /admin/ingest\n  '
curl -s -X POST -H "Authorization: Bearer $ADMIN" --data-binary @examples/transactions.csv "$BASE/admin/ingest"; printf '\n'

hr "final balances"
show GET /accounts/member-123 "$ADMIN"
show GET /accounts/member-456 "$ADMIN"

printf '\n\033[1m✔ done\033[0m (throwaway db: %s)\n' "$DB"
