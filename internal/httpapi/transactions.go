package httpapi

import (
	"errors"
	"net/http"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/wallet"
)

// handleTransaction records an earn or spend against the account in the path.
// Members may write only their own account; admins any. Body is the transaction
// wire format {ref, kind, points, occurred_at?}; account_id, if present, must
// match the path.
func (s *Server) handleTransaction(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	if !s.authz.Can(p, auth.ActionWriteAccount, id) {
		forbidden(w)
		return
	}
	var tx wallet.Transaction
	if err := decodeJSON(r, &tx); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if tx.AccountID != "" && tx.AccountID != id {
		writeError(w, http.StatusBadRequest, "account_id does not match path")
		return
	}
	if tx.Ref == "" {
		writeError(w, http.StatusBadRequest, "ref is required")
		return
	}
	tx.AccountID = id
	res, err := s.store.ApplyTransaction(r.Context(), tx)
	writeResult(w, res, err)
}

// handleAdjust applies an admin balance adjustment to the account in the path
// (admin only). Body: {ref, amount, reason}. amount is signed.
func (s *Server) handleAdjust(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	if !s.authz.Can(p, auth.ActionAdjust, id) {
		forbidden(w)
		return
	}
	var req struct {
		Ref    string `json:"ref"`
		Amount int64  `json:"amount"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Ref == "" {
		writeError(w, http.StatusBadRequest, "ref is required")
		return
	}
	res, err := s.store.Adjust(r.Context(), req.Ref, id, req.Amount, req.Reason)
	writeResult(w, res, err)
}

// writeResult renders the outcome of a ledger operation. Accepted and duplicate
// both return 200 with the Result (a duplicate is the idempotent no-op — already
// applied — and the Result's outcome field says so); other errors map to their
// status codes.
func writeResult(w http.ResponseWriter, res wallet.Result, err error) {
	switch {
	case err == nil, errors.Is(err, wallet.ErrDuplicateRef):
		writeJSON(w, http.StatusOK, res)
	default:
		writeDomainError(w, err)
	}
}
