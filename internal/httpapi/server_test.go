package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/store/sqlite"
	"LordFoom/points-wallet/internal/wallet"
)

func newTestServer(t *testing.T) (*Server, *auth.Authenticator, wallet.Store) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "wallet.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	a, err := auth.New("test-secret", time.Hour)
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	return NewServer(st, a, auth.StaticAuthorizer{}), a, st
}

func mint(t *testing.T, a *auth.Authenticator, role auth.Role, accountID string) string {
	t.Helper()
	tok, err := a.Issue(auth.Principal{AccountID: accountID, Role: role})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return tok
}

func seed(t *testing.T, st wallet.Store, id, name string) {
	t.Helper()
	if err := st.CreateAccount(context.Background(), wallet.Account{AccountID: id, Name: name}); err != nil {
		t.Fatalf("seed account %q: %v", id, err)
	}
}

func do(t *testing.T, srv *Server, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestUnauthorized(t *testing.T) {
	srv, _, _ := newTestServer(t)
	if rec := do(t, srv, "GET", "/accounts/member-123", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", rec.Code)
	}
	if rec := do(t, srv, "GET", "/accounts/member-123", "garbage", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("bad token: status = %d, want 401", rec.Code)
	}
}

func TestCreateAccountRequiresAdmin(t *testing.T) {
	srv, a, _ := newTestServer(t)
	member := mint(t, a, auth.RoleMember, "member-123")
	rec := do(t, srv, "POST", "/accounts", member, map[string]any{"account_id": "new", "name": "New"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

func TestCreateAccountAdmin(t *testing.T) {
	srv, a, _ := newTestServer(t)
	admin := mint(t, a, auth.RoleAdmin, "ops")
	rec := do(t, srv, "POST", "/accounts", admin, map[string]any{"account_id": "member-123", "name": "Rina"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body)
	}
	var got wallet.Account
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AccountID != "member-123" || got.Role != "member" {
		t.Errorf("created = %+v, want id=member-123 role=member", got)
	}
}

func TestGetAccountOwnership(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")

	if rec := do(t, srv, "GET", "/accounts/member-123", member, nil); rec.Code != http.StatusOK {
		t.Errorf("own: status = %d, want 200", rec.Code)
	}
	if rec := do(t, srv, "GET", "/accounts/member-999", member, nil); rec.Code != http.StatusForbidden {
		t.Errorf("other: status = %d, want 403", rec.Code)
	}
	admin := mint(t, a, auth.RoleAdmin, "ops")
	if rec := do(t, srv, "GET", "/accounts/member-123", admin, nil); rec.Code != http.StatusOK {
		t.Errorf("admin any: status = %d, want 200", rec.Code)
	}
}

func TestGetAccountNotFound(t *testing.T) {
	srv, a, _ := newTestServer(t)
	admin := mint(t, a, auth.RoleAdmin, "ops")
	if rec := do(t, srv, "GET", "/accounts/ghost", admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestUpdateOwnName(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")

	rec := do(t, srv, "PATCH", "/accounts/member-123", member, map[string]any{"name": "Rina Patel"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	var got wallet.Account
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "Rina Patel" {
		t.Errorf("name = %q, want Rina Patel", got.Name)
	}
	if rec := do(t, srv, "PATCH", "/accounts/member-999", member, map[string]any{"name": "x"}); rec.Code != http.StatusForbidden {
		t.Errorf("update other: status = %d, want 403", rec.Code)
	}
}

func TestSetRole(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	admin := mint(t, a, auth.RoleAdmin, "ops")

	if rec := do(t, srv, "PUT", "/accounts/member-123/role", admin, map[string]any{"role": "admin"}); rec.Code != http.StatusOK {
		t.Fatalf("set role: status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, srv, "PUT", "/accounts/member-123/role", admin, map[string]any{"role": "root"}); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid role: status = %d, want 400", rec.Code)
	}
	member := mint(t, a, auth.RoleMember, "member-123")
	if rec := do(t, srv, "PUT", "/accounts/member-123/role", member, map[string]any{"role": "admin"}); rec.Code != http.StatusForbidden {
		t.Errorf("member set role: status = %d, want 403", rec.Code)
	}
}
