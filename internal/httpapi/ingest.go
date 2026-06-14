package httpapi

import (
	"net/http"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/ingest"
)

// handleIngest runs a CSV batch through the wallet (admin only). The request body
// is the raw CSV; the response is the ingest Summary. The same ingest.Process
// powers the CLI, so both paths share the idempotency and audit behaviour.
func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if !s.authz.Can(p, auth.ActionIngest, "") {
		forbidden(w)
		return
	}
	summary, err := ingest.Process(r.Context(), r.Body, s.store)
	if err != nil {
		// A bad header or unreadable body is a client error.
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
