package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"LordFoom/points-wallet/internal/auth"
)

func postCSV(t *testing.T, srv *Server, token, csv string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/admin/ingest", strings.NewReader(csv))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestIngestEndpointAdmin(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	admin := mint(t, a, auth.RoleAdmin, "ops")

	csv := "ref,account_id,kind,points,occurred_at\n" +
		"tx-1,member-123,earn,150,2024-06-01T10:00:00Z\n"
	rec := postCSV(t, srv, admin, csv)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if got := rec.Body.String(); !strings.Contains(got, `"accepted":1`) {
		t.Errorf("body = %s, want accepted:1", got)
	}
}

func TestIngestEndpointForbiddenForMember(t *testing.T) {
	srv, a, _ := newTestServer(t)
	member := mint(t, a, auth.RoleMember, "member-123")
	rec := postCSV(t, srv, member, "ref,account_id,kind,points,occurred_at\n")
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}
