# Prompt log

A near-verbatim, chronological record of the prompts used to build this project
with Claude Code (Opus 4.8), with a short note on what each led to. The
collaboration was deliberately **design-first and interrogative** — many
decisions came from challenging a first proposal rather than accepting it.

(This is the raw log; see `prompt_examples.md` for the curated highlights.)

## Scaffolding & philosophy

- `/init` → generated the initial `CLAUDE.md` from the spec.
- *what is a go idiomatic scaffold?* → flat `cmd/` + `internal/`, package-by-feature.
- *let's dig into why you have chosen cli, rather than an endpoint, for batch?* → settled on a shared core + dual adapter (CLI **and** admin endpoint).
- *yes, update CLAUDE.md with the dual-adapter approach*
- *scaffold the project* → clarified scope (see below).
- *why sqlite and not postgres?* → SQLite for zero-setup; kept swappable behind an interface.
- *go with sqlite, scaffold it — but definitely make it swappable please* → `wallet.Store` interface as the seam.

## Module & tooling

- *what is the module declaration doing?*
- *can we do LordFoom/points-wallet? … don't want to be tied to github* → domainless module path.
- *i will want folks to be able to download and compile it though … obviously?* → confirmed clone-and-build works regardless of module path.
- *update to the most recent stable version … if we are not on it* → on Go 1.26 already.
- *please explain the command you were about to run?* → explained each diagnostic before running.

## Data model

- *By scaffold I understood … no implementation. … start with the data model* → "scaffold" = structure only; pivoted to model-first.
- *i would like to have an id for each of the tables — are there downsides?* → discussed surrogate vs natural keys.
- *surrogate id for each table please* → surrogate `id` PKs, natural keys `UNIQUE`.
- (FK target decision) → foreign keys reference the surrogate `id`.
- *can we try both store in column and store as transactions? … replay … but also O(1)* → materialized balance over an event ledger; defining invariant `balance == SUM(amount)`.
- *definitely a db table* → audit trail as a DB table.
- *is delta the idiomatic name for a transaction?* → discussed ledger naming.
- *what is the accounting idiomatic term? i would have thought amount works tbh* → renamed `delta` → signed `amount` (single-entry ledger).
- *would having the direction prevent full table scans?* → no; the lever is a covering index, not a direction column.
- *yes, include the covering index* → `(account_id_fk, amount)` for index-only reconciliation.

## Dependencies

- *what is the idiomatic go sql migrate / orm / test package?* → surveyed goose/migrate, raw `database/sql`, stdlib `testing`.
- *i want to use as few imported packages as possible … std lib* → stdlib-first policy recorded.
- *if we need a package, that's fine … Your driver pick is good* → only third-party dep is `modernc.org/sqlite` (pure Go).

## Testing approach & domain types

- *how will we test … also … a test client, i always create one* → testing strategy (real-SQLite integration, `-race` concurrency, hand-written fakes); reference client noted for later.
- *please do create the domain objects and tests*
- *i note you're using delta still?* → fixed leftover `delta` → `amount` in the `Store` interface.
- *let us make adjustment also idempotent by having a reference for it too?* → `Adjust` gained a `ref` (shared idempotency namespace).
- *what is going on here? func TestKindValid … (trying to learn)* → explained the table-driven test idiom.
- *let us do the flat version for now* → kept the flat table test.

## Store layer (incremental)

- *Let us start with the README.md … start with installation instructions* → README skeleton first.
- *Let us commit, but not push, the datastore stuff first*
- *Commit the domain types*
- *am i being silly in not using some other migration tool? or am i being savvy?* → hand-rolled runner justified for scope.
- *but if we want … postgres … multiple developers … then we would use goose?* → mapped the upgrade trigger to goose.
- *proceed with the runner* → embedded forward-only migration runner.
- *proceed with step 2 — but we also need an update account* → added `UpdateAccount`.
- *is this done in a way we can swap out to postgres if needed?* → confirmed the seam; SQLite specifics sealed in the store package.
- *should we really be checking assertReconciled every time? … am i overthinking?* → keep in tests, never in the runtime hot path.
- *commit step 3 … prefer terseness* → terser commit messages from here.
- *commit step 4 / step 5 then proceed*

## Access control

- *let us chat about the access control before we go ahead* → laid out token/role options.
- *HMAC-signed, add expiry, mint out-of-band, member can update own name — how are we handling roles … role_rights, or what?* → predicate/Authorizer over DB-RBAC (rules are ownership-scoped).
- *how do we know if a user is a normal user or an admin?* → role carried in the signed token.
- *how do … the maintainers … know which user is admin/other … check the db … extend into full db-backed RBAC?* → store role on the account (DB-as-truth, auditable); `Authorizer` interface keeps RBAC additive.
- *we are adding the role to the users, yes?* → migration `0002` adds `accounts.role`.
- *go ahead, then do 4b*

## HTTP, ingest, cmd

- *commit … then proceed with HTTP / ingest / cmd* (per phase)
- *test client we can emulate something using curl pls?* → `examples/demo.sh` reference client.

## Docs & wrap-up

- *can you create the SOLUTION.md … put all the notes … :blush:*
- *also, we must discuss trade offs* → trade-offs woven through + a summary table.
- *i do want to have tokens expire — also want the framing strengthened* → concrete expiry; strengthened the concurrency argument.
- *now go over it and tighten it up please* → trimmed SOLUTION.md.
- *don't commit docs yet*
- *update SOLUTION.md but do not commit my notes*
- *how much do we have left to do? Possible to get a list of prompts?* → produced this log.
- *the README says … <repository-url> … scan through for similar inconsistencies* → fixed the clone URL, aligned the example secret, refreshed stale status in CLAUDE.md.
