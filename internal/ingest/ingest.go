// Package ingest applies a CSV batch of transactions through the wallet,
// producing a summary and leaving an audit trail. It is the shared core behind
// both the ingest CLI and the admin batch endpoint: it depends only on the
// narrow Applier interface (which wallet.Store satisfies), not on a database.
package ingest

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"LordFoom/points-wallet/internal/wallet"
)

// Applier is the subset of wallet.Store that ingestion needs.
type Applier interface {
	ApplyTransaction(ctx context.Context, tx wallet.Transaction) (wallet.Result, error)
	Audit(ctx context.Context, e wallet.AuditEntry) error
}

// Summary counts the outcome of an ingestion run.
type Summary struct {
	Processed  int `json:"processed"`
	Accepted   int `json:"accepted"`
	Rejected   int `json:"rejected"`
	Duplicates int `json:"duplicates"`
}

// columns holds the index of each required field within a CSV row.
type columns struct{ ref, account, kind, points, occurred int }

// Process reads CSV transactions from r and applies each through applier,
// returning a Summary. Per-row problems (malformed rows, parse failures, store
// rejections) are counted, not fatal; an error is returned only for an
// unusable input (missing/invalid header or a reader failure). Store-level
// attempts are audited by the store; rows that fail before reaching the store
// are audited here, so every attempt is recorded.
func Process(ctx context.Context, r io.Reader, applier Applier) (Summary, error) {
	cr := csv.NewReader(r)
	cr.TrimLeadingSpace = true

	header, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return Summary{}, errors.New("csv: empty input (no header row)")
		}
		return Summary{}, fmt.Errorf("csv: read header: %w", err)
	}
	cols, err := mapColumns(header)
	if err != nil {
		return Summary{}, err
	}

	var sum Summary
	for {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Malformed row (e.g. wrong field count). Count and audit; continue.
			sum.Processed++
			sum.Rejected++
			_ = applier.Audit(ctx, wallet.AuditEntry{
				Outcome: wallet.OutcomeRejected,
				Reason:  "malformed CSV row: " + err.Error(),
			})
			continue
		}
		sum.Processed++

		tx, perr := parseRow(rec, cols)
		if perr != nil {
			sum.Rejected++
			_ = applier.Audit(ctx, wallet.AuditEntry{
				Ref:       strings.TrimSpace(rec[cols.ref]),
				AccountID: strings.TrimSpace(rec[cols.account]),
				Outcome:   wallet.OutcomeRejected,
				Reason:    perr.Error(),
			})
			continue
		}

		res, aerr := applier.ApplyTransaction(ctx, tx)
		switch {
		case aerr == nil && res.Outcome == wallet.OutcomeAccepted:
			sum.Accepted++
		case errors.Is(aerr, wallet.ErrDuplicateRef):
			sum.Duplicates++
		default:
			sum.Rejected++
		}
	}
	return sum, nil
}

// mapColumns locates the required fields by header name (order-independent).
func mapColumns(header []string) (columns, error) {
	pos := make(map[string]int, len(header))
	for i, h := range header {
		pos[strings.ToLower(strings.TrimSpace(h))] = i
	}
	var missing []string
	get := func(name string) int {
		if i, ok := pos[name]; ok {
			return i
		}
		missing = append(missing, name)
		return -1
	}
	c := columns{
		ref:      get("ref"),
		account:  get("account_id"),
		kind:     get("kind"),
		points:   get("points"),
		occurred: get("occurred_at"),
	}
	if len(missing) > 0 {
		return columns{}, fmt.Errorf("csv: missing required columns: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

// parseRow turns a CSV record into a Transaction. It handles structural parsing
// only (ref presence, numeric points, timestamp); business validation (kind,
// sign, balance) is left to the store so there is a single source of truth.
func parseRow(rec []string, c columns) (wallet.Transaction, error) {
	ref := strings.TrimSpace(rec[c.ref])
	if ref == "" {
		return wallet.Transaction{}, errors.New("missing ref")
	}
	points, err := strconv.ParseInt(strings.TrimSpace(rec[c.points]), 10, 64)
	if err != nil {
		return wallet.Transaction{}, fmt.Errorf("invalid points %q", strings.TrimSpace(rec[c.points]))
	}
	tx := wallet.Transaction{
		Ref:       ref,
		AccountID: strings.TrimSpace(rec[c.account]),
		Kind:      wallet.Kind(strings.TrimSpace(rec[c.kind])),
		Points:    points,
	}
	if occ := strings.TrimSpace(rec[c.occurred]); occ != "" {
		t, err := time.Parse(time.RFC3339, occ)
		if err != nil {
			return wallet.Transaction{}, fmt.Errorf("invalid occurred_at %q", occ)
		}
		tx.OccurredAt = t
	}
	return tx, nil
}
