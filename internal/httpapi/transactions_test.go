package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/wallet"
)

func resultOf(t *testing.T, rec interface{ Bytes() []byte }) wallet.Result {
	t.Helper()
	var res wallet.Result
	if err := json.Unmarshal(rec.Bytes(), &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return res
}

func TestTransactionEarnThenSpend(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")

	rec := do(t, srv, "POST", "/accounts/member-123/transactions", member,
		map[string]any{"ref": "tx-1", "kind": "earn", "points": 150})
	if rec.Code != http.StatusOK {
		t.Fatalf("earn: status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if res := resultOf(t, rec.Body); res.Outcome != wallet.OutcomeAccepted || res.Balance != 150 {
		t.Fatalf("earn result = %+v, want accepted 150", res)
	}

	rec = do(t, srv, "POST", "/accounts/member-123/transactions", member,
		map[string]any{"ref": "tx-2", "kind": "spend", "points": 50})
	if res := resultOf(t, rec.Body); res.Balance != 100 {
		t.Errorf("spend balance = %d, want 100", res.Balance)
	}
}

func TestTransactionForbiddenForOtherAccount(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-999", "Other")
	member := mint(t, a, auth.RoleMember, "member-123")
	rec := do(t, srv, "POST", "/accounts/member-999/transactions", member,
		map[string]any{"ref": "tx-1", "kind": "earn", "points": 10})
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

func TestTransactionInsufficientPoints(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")
	rec := do(t, srv, "POST", "/accounts/member-123/transactions", member,
		map[string]any{"ref": "tx-1", "kind": "spend", "points": 50})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", rec.Code)
	}
}

func TestTransactionDuplicateIsIdempotent(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")
	body := map[string]any{"ref": "tx-1", "kind": "earn", "points": 100}

	if rec := do(t, srv, "POST", "/accounts/member-123/transactions", member, body); rec.Code != http.StatusOK {
		t.Fatalf("first: status = %d, want 200", rec.Code)
	}
	rec := do(t, srv, "POST", "/accounts/member-123/transactions", member, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate: status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	res := resultOf(t, rec.Body)
	if res.Outcome != wallet.OutcomeDuplicate || res.Balance != 100 {
		t.Errorf("duplicate result = %+v, want duplicate 100 (not double-counted)", res)
	}
}

func TestTransactionInvalidKind(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")
	rec := do(t, srv, "POST", "/accounts/member-123/transactions", member,
		map[string]any{"ref": "tx-1", "kind": "topup", "points": 10})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestTransactionAccountMismatch(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")
	member := mint(t, a, auth.RoleMember, "member-123")
	rec := do(t, srv, "POST", "/accounts/member-123/transactions", member,
		map[string]any{"ref": "tx-1", "account_id": "member-999", "kind": "earn", "points": 10})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestAdjustAdminOnly(t *testing.T) {
	srv, a, st := newTestServer(t)
	seed(t, st, "member-123", "Rina")

	member := mint(t, a, auth.RoleMember, "member-123")
	if rec := do(t, srv, "POST", "/accounts/member-123/adjustments", member,
		map[string]any{"ref": "adj-1", "amount": 50, "reason": "grant"}); rec.Code != http.StatusForbidden {
		t.Errorf("member adjust: status = %d, want 403", rec.Code)
	}

	admin := mint(t, a, auth.RoleAdmin, "ops")
	rec := do(t, srv, "POST", "/accounts/member-123/adjustments", admin,
		map[string]any{"ref": "adj-1", "amount": 50, "reason": "grant"})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin adjust: status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if res := resultOf(t, rec.Body); res.Balance != 50 {
		t.Errorf("adjust balance = %d, want 50", res.Balance)
	}
}
