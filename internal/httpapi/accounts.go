package httpapi

import (
	"net/http"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/wallet"
)

// handleCreateAccount creates an account (admin only). Body: {account_id, name,
// role?}. Responds 201 with the created account.
func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if !s.authz.Can(p, auth.ActionManageAccounts, "") {
		forbidden(w)
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
		Name      string `json:"name"`
		Role      string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.AccountID == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "account_id and name are required")
		return
	}
	if err := s.store.CreateAccount(r.Context(),
		wallet.Account{AccountID: req.AccountID, Name: req.Name, Role: req.Role}); err != nil {
		writeDomainError(w, err)
		return
	}
	created, err := s.store.GetAccount(r.Context(), req.AccountID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleGetAccount returns an account and its balance. Members may read only
// their own; admins any.
func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	if !s.authz.Can(p, auth.ActionReadAccount, id) {
		forbidden(w)
		return
	}
	a, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// handleUpdateAccount updates an account's name. Members may update only their
// own; admins any. Body: {name}.
func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	if !s.authz.Can(p, auth.ActionUpdateAccount, id) {
		forbidden(w)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	a, err := s.store.UpdateAccount(r.Context(), id, req.Name)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// handleSetRole sets an account's role (admin only). Body: {role}.
func (s *Server) handleSetRole(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	if !s.authz.Can(p, auth.ActionManageAccounts, id) {
		forbidden(w)
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	a, err := s.store.SetAccountRole(r.Context(), id, req.Role)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}
