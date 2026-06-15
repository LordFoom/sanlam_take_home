// Package httpapi exposes the wallet over HTTP: bearer-token authentication,
// role authorization, and JSON handlers over a wallet.Store. It depends only on
// the wallet.Store interface and the auth package, so it is independent of the
// storage engine.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/wallet"
)

// Server routes HTTP requests to wallet operations.
type Server struct {
	store wallet.Store
	auth  *auth.Authenticator
	authz auth.Authorizer
	mux   *http.ServeMux
}

// NewServer wires the dependencies and returns a ready http.Handler.
func NewServer(store wallet.Store, a *auth.Authenticator, az auth.Authorizer) *Server {
	s := &Server{store: store, auth: a, authz: az, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	s.mux.HandleFunc("POST /accounts", s.protected(s.handleCreateAccount))
	s.mux.HandleFunc("GET /accounts/{id}", s.protected(s.handleGetAccount))
	s.mux.HandleFunc("PATCH /accounts/{id}", s.protected(s.handleUpdateAccount))
	s.mux.HandleFunc("PUT /accounts/{id}/role", s.protected(s.handleSetRole))
	s.mux.HandleFunc("POST /accounts/{id}/transactions", s.protected(s.handleTransaction))
	s.mux.HandleFunc("POST /accounts/{id}/adjustments", s.protected(s.handleAdjust))
	s.mux.HandleFunc("POST /admin/ingest", s.protected(s.handleIngest))
}

// authedHandler is a handler that runs only after authentication, receiving the
// verified principal.
type authedHandler func(http.ResponseWriter, *http.Request, auth.Principal)

// protected adapts an authedHandler into an http.HandlerFunc, rejecting requests
// without a valid bearer token (401).
func (s *Server) protected(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.principal(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		h(w, r, p)
	}
}

// principal extracts and verifies the bearer token from the Authorization header.
func (s *Server) principal(r *http.Request) (auth.Principal, error) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	return s.auth.Verify(h[len(prefix):])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func forbidden(w http.ResponseWriter) { writeError(w, http.StatusForbidden, "forbidden") }

// decodeJSON decodes the request body strictly (unknown fields are rejected).
func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// writeDomainError maps a wallet domain error to an HTTP status code.
func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, wallet.ErrAccountNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, wallet.ErrAccountExists), errors.Is(err, wallet.ErrDuplicateRef):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, wallet.ErrInsufficientPoints):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, wallet.ErrInvalidKind),
		errors.Is(err, wallet.ErrInvalidPoints),
		errors.Is(err, wallet.ErrInvalidAmount),
		errors.Is(err, wallet.ErrInvalidRole):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
