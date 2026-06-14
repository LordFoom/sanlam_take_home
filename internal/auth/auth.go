// Package auth provides stateless, HMAC-signed bearer tokens and role-based
// authorization for the wallet.
//
// Token shape:
//
//	base64url("<role>:<account_id>:<exp>") + "." + hex(HMAC-SHA256(payload, secret))
//
// The payload carries the principal (role + account id) and an absolute expiry
// (Unix seconds) in the clear; the HMAC signature over the encoded payload binds
// it to the server secret. A token is verified by recomputing the signature and
// comparing in constant time, then checking expiry — so no server-side session or
// token store is needed. The signature is not encryption: the payload is readable,
// which is fine because it holds no secrets, only an identity the server signed.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Role is a coarse permission level.
type Role string

const (
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return r == RoleMember || r == RoleAdmin }

// Principal is the authenticated identity carried by a token.
type Principal struct {
	AccountID string
	Role      Role
}

// IsAdmin reports whether the principal has the admin role.
func (p Principal) IsAdmin() bool { return p.Role == RoleAdmin }

// Token errors.
var (
	// ErrInvalidToken is returned for a missing, malformed, or wrongly-signed token.
	ErrInvalidToken = errors.New("invalid token")
	// ErrTokenExpired is returned for a well-formed token whose expiry has passed.
	ErrTokenExpired = errors.New("token expired")
)

// Authenticator issues and verifies tokens using a shared secret and TTL.
type Authenticator struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time // injectable for tests
}

// New returns an Authenticator keyed by secret (non-empty) issuing tokens that
// live for ttl (positive).
func New(secret string, ttl time.Duration) (*Authenticator, error) {
	if secret == "" {
		return nil, errors.New("auth: empty secret")
	}
	if ttl <= 0 {
		return nil, errors.New("auth: ttl must be positive")
	}
	return &Authenticator{secret: []byte(secret), ttl: ttl, now: time.Now}, nil
}

// Issue returns a signed token for p, expiring after the configured TTL.
func (a *Authenticator) Issue(p Principal) (string, error) {
	if !p.Role.Valid() {
		return "", fmt.Errorf("auth: invalid role %q", p.Role)
	}
	exp := a.now().Add(a.ttl).Unix()
	payload := fmt.Sprintf("%s:%s:%d", p.Role, p.AccountID, exp)
	enc := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return enc + "." + a.sign(enc), nil
}

// Verify parses and validates a token, returning its Principal. It returns
// ErrInvalidToken for any malformed token or signature mismatch, and
// ErrTokenExpired for a valid token past its expiry.
func (a *Authenticator) Verify(token string) (Principal, error) {
	enc, sig, ok := strings.Cut(token, ".")
	if !ok {
		return Principal{}, ErrInvalidToken
	}
	// Constant-time compare to avoid leaking the signature via timing.
	if !hmac.Equal([]byte(a.sign(enc)), []byte(sig)) {
		return Principal{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return Principal{}, ErrInvalidToken
	}

	// payload = "<role>:<account_id>:<exp>". The account id is the middle field;
	// rejoin it so an id containing ':' would still parse (role and exp are fixed
	// at the ends).
	parts := strings.Split(string(raw), ":")
	if len(parts) < 3 {
		return Principal{}, ErrInvalidToken
	}
	role := Role(parts[0])
	accountID := strings.Join(parts[1:len(parts)-1], ":")
	exp, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil || !role.Valid() {
		return Principal{}, ErrInvalidToken
	}
	if a.now().Unix() >= exp {
		return Principal{}, ErrTokenExpired
	}
	return Principal{AccountID: accountID, Role: role}, nil
}

// sign returns the hex HMAC-SHA256 of enc under the server secret.
func (a *Authenticator) sign(enc string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(enc))
	return hex.EncodeToString(m.Sum(nil))
}
