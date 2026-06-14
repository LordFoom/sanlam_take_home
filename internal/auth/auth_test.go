package auth

import (
	"errors"
	"testing"
	"time"
)

func newAuth(t *testing.T) *Authenticator {
	t.Helper()
	a, err := New("test-secret", time.Hour)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

func TestIssueVerifyRoundTrip(t *testing.T) {
	a := newAuth(t)
	for _, p := range []Principal{
		{AccountID: "member-123", Role: RoleMember},
		{AccountID: "ops", Role: RoleAdmin},
	} {
		tok, err := a.Issue(p)
		if err != nil {
			t.Fatalf("issue %+v: %v", p, err)
		}
		got, err := a.Verify(tok)
		if err != nil {
			t.Fatalf("verify %+v: %v", p, err)
		}
		if got != p {
			t.Errorf("round-trip = %+v, want %+v", got, p)
		}
	}
}

func TestIssueInvalidRole(t *testing.T) {
	a := newAuth(t)
	if _, err := a.Issue(Principal{AccountID: "x", Role: Role("root")}); err == nil {
		t.Fatal("expected error issuing token with invalid role")
	}
}

func TestVerifyRejectsMalformed(t *testing.T) {
	a := newAuth(t)
	for _, tok := range []string{
		"",            // empty
		"no-dot",      // missing separator
		"abc.def",     // bad base64 / bad sig
		"x.y.z",       // extra parts in the wrong place
	} {
		if _, err := a.Verify(tok); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("Verify(%q) = %v, want ErrInvalidToken", tok, err)
		}
	}
}

func TestVerifyRejectsTampered(t *testing.T) {
	a := newAuth(t)
	tok, err := a.Issue(Principal{AccountID: "member-123", Role: RoleMember})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	// Flip the last character of the signature.
	tampered := tok[:len(tok)-1] + flip(tok[len(tok)-1])
	if _, err := a.Verify(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify(tampered) = %v, want ErrInvalidToken", err)
	}
}

func TestVerifyWrongSecret(t *testing.T) {
	a := newAuth(t)
	other, _ := New("different-secret", time.Hour)
	tok, err := a.Issue(Principal{AccountID: "member-123", Role: RoleMember})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := other.Verify(tok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify with wrong secret = %v, want ErrInvalidToken", err)
	}
}

func TestVerifyExpired(t *testing.T) {
	a := newAuth(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return base }

	tok, err := a.Issue(Principal{AccountID: "member-123", Role: RoleMember})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	// Still valid just before expiry.
	a.now = func() time.Time { return base.Add(59 * time.Minute) }
	if _, err := a.Verify(tok); err != nil {
		t.Fatalf("verify before expiry: %v", err)
	}
	// Expired past the TTL.
	a.now = func() time.Time { return base.Add(2 * time.Hour) }
	if _, err := a.Verify(tok); !errors.Is(err, ErrTokenExpired) {
		t.Errorf("verify after expiry = %v, want ErrTokenExpired", err)
	}
}

func TestStaticAuthorizer(t *testing.T) {
	member := Principal{AccountID: "member-123", Role: RoleMember}
	admin := Principal{AccountID: "ops", Role: RoleAdmin}
	var az StaticAuthorizer

	cases := []struct {
		name    string
		p       Principal
		action  Action
		account string
		want    bool
	}{
		{"member reads own", member, ActionReadAccount, "member-123", true},
		{"member reads other", member, ActionReadAccount, "member-999", false},
		{"member writes own", member, ActionWriteAccount, "member-123", true},
		{"member updates own", member, ActionUpdateAccount, "member-123", true},
		{"member updates other", member, ActionUpdateAccount, "member-999", false},
		{"member cannot adjust", member, ActionAdjust, "member-123", false},
		{"member cannot manage", member, ActionManageAccounts, "", false},
		{"member cannot ingest", member, ActionIngest, "", false},
		{"admin reads any", admin, ActionReadAccount, "member-999", true},
		{"admin writes any", admin, ActionWriteAccount, "member-999", true},
		{"admin adjusts", admin, ActionAdjust, "member-999", true},
		{"admin manages", admin, ActionManageAccounts, "", true},
		{"admin ingests", admin, ActionIngest, "", true},
	}
	for _, c := range cases {
		if got := az.Can(c.p, c.action, c.account); got != c.want {
			t.Errorf("%s: Can = %v, want %v", c.name, got, c.want)
		}
	}
}

// flip returns a different byte than b (as a 1-char string), to corrupt a token.
func flip(b byte) string {
	if b == 'a' {
		return "b"
	}
	return "a"
}
