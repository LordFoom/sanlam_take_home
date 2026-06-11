-- 0001_init.sql — loyalty points wallet schema.
--
-- Design notes:
--   * Every table has a surrogate INTEGER PRIMARY KEY; natural keys (account_id,
--     ref) are UNIQUE NOT NULL. Foreign keys reference the surrogate id.
--   * The `transactions` ledger is the source of truth. `accounts.balance` is a
--     cached projection kept in sync atomically on each write, so reads are O(1)
--     while the balance stays reconstructable: balance == SUM(amount) per account.
--   * `amount` is a signed integer (earn > 0, spend < 0). A CHECK keeps the sign
--     consistent with `kind` so a ledger replay is never ambiguous.
--   * Timestamps are TEXT in RFC3339 — SQLite has no native datetime type and
--     ISO-8601 strings sort chronologically and stay engine-portable.

PRAGMA foreign_keys = ON;

CREATE TABLE accounts (
    id          INTEGER PRIMARY KEY,
    account_id  TEXT    NOT NULL UNIQUE,        -- external/business key ("member-123")
    name        TEXT    NOT NULL,
    balance     INTEGER NOT NULL DEFAULT 0,     -- cached projection of SUM(amount)
    created_at  TEXT    NOT NULL                -- RFC3339
);

CREATE TABLE transactions (                     -- append-only ledger = source of truth
    id             INTEGER PRIMARY KEY,
    ref            TEXT    NOT NULL UNIQUE,      -- idempotency key: applied at most once
    account_id_fk  INTEGER NOT NULL REFERENCES accounts(id),
    kind           TEXT    NOT NULL CHECK (kind IN ('earn','spend','adjust')),
    amount         INTEGER NOT NULL CHECK (amount <> 0),   -- signed: earn>0, spend<0
    occurred_at    TEXT    NOT NULL,            -- business time (from input)
    applied_at     TEXT    NOT NULL,            -- commit time
    -- keep kind and the sign of amount consistent so replay is unambiguous:
    CHECK ((kind = 'earn'  AND amount > 0)
        OR (kind = 'spend' AND amount < 0)
        OR (kind = 'adjust'))
);

-- Covering index: SUM(amount) WHERE account_id_fk = ? is satisfied entirely from
-- the index (index-only scan, no table access). Leading column also serves plain
-- "filter by account" lookups, so no separate single-column index is needed.
CREATE INDEX idx_tx_account_amount ON transactions(account_id_fk, amount);

CREATE TABLE audit_log (                         -- every attempt, accepted or not
    id          INTEGER PRIMARY KEY,
    ref         TEXT,                            -- nullable: a malformed row may lack one
    account_id  TEXT,                            -- raw input string, NOT an FK (logs bad accounts too)
    outcome     TEXT    NOT NULL CHECK (outcome IN ('accepted','duplicate','rejected')),
    reason      TEXT,
    at          TEXT    NOT NULL                 -- RFC3339
);
