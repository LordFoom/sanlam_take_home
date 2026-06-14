package auth

// Action is a permission-checked operation. Routing every authorization decision
// through Authorizer.Can keyed by Action is the seam that lets us later swap the
// in-code rules for DB-backed RBAC without touching call sites.
type Action int

const (
	// ActionReadAccount: read an account and its balance.
	ActionReadAccount Action = iota
	// ActionWriteAccount: submit earn/spend against an account.
	ActionWriteAccount
	// ActionUpdateAccount: update an account's mutable fields (e.g. name).
	ActionUpdateAccount
	// ActionAdjust: apply an admin balance adjustment.
	ActionAdjust
	// ActionManageAccounts: create accounts and set roles.
	ActionManageAccounts
	// ActionIngest: run batch CSV ingestion.
	ActionIngest
)

// Authorizer decides whether a principal may perform an action, optionally
// against a specific account (accountID is ignored for account-independent
// actions such as ActionManageAccounts and ActionIngest).
type Authorizer interface {
	Can(p Principal, action Action, accountID string) bool
}

// StaticAuthorizer enforces the role rules in code. Members may act only on their
// own account (read/write/update); admins may act on any account and may adjust,
// manage accounts, and ingest.
type StaticAuthorizer struct{}

// Can implements Authorizer.
func (StaticAuthorizer) Can(p Principal, action Action, accountID string) bool {
	switch action {
	case ActionReadAccount, ActionWriteAccount, ActionUpdateAccount:
		// Ownership-scoped: admins any account, members only their own.
		return p.Role == RoleAdmin || (p.Role == RoleMember && p.AccountID == accountID)
	case ActionAdjust, ActionManageAccounts, ActionIngest:
		return p.Role == RoleAdmin
	default:
		return false
	}
}
