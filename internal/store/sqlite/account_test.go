package sqlite

import (
	"context"
	"errors"
	"testing"

	"LordFoom/points-wallet/internal/wallet"
)

func TestCreateAndGetAccount(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	if err := st.CreateAccount(ctx, wallet.Account{AccountID: "member-123", Name: "Rina"}); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := st.GetAccount(ctx, "member-123")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.AccountID != "member-123" || got.Name != "Rina" {
		t.Errorf("got %+v, want id=member-123 name=Rina", got)
	}
	if got.Balance != 0 {
		t.Errorf("new account balance = %d, want 0", got.Balance)
	}
	if got.CreatedAt.IsZero() {
		t.Error("created_at was not set")
	}
	if got.Role != "member" {
		t.Errorf("default role = %q, want member", got.Role)
	}
}

func TestCreateAccountDuplicate(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	acc := wallet.Account{AccountID: "member-123", Name: "Rina"}
	if err := st.CreateAccount(ctx, acc); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := st.CreateAccount(ctx, acc); !errors.Is(err, wallet.ErrAccountExists) {
		t.Fatalf("duplicate create error = %v, want ErrAccountExists", err)
	}
}

func TestGetAccountNotFound(t *testing.T) {
	st := openTemp(t)
	if _, err := st.GetAccount(context.Background(), "nope"); !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Fatalf("get missing error = %v, want ErrAccountNotFound", err)
	}
}

func TestUpdateAccountName(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	if err := st.CreateAccount(ctx, wallet.Account{AccountID: "member-123", Name: "Rina"}); err != nil {
		t.Fatalf("create: %v", err)
	}

	updated, err := st.UpdateAccount(ctx, "member-123", "Rina Patel")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "Rina Patel" {
		t.Errorf("returned name = %q, want %q", updated.Name, "Rina Patel")
	}

	got, err := st.GetAccount(ctx, "member-123")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if got.Name != "Rina Patel" {
		t.Errorf("persisted name = %q, want %q", got.Name, "Rina Patel")
	}
}

func TestUpdateAccountNotFound(t *testing.T) {
	st := openTemp(t)
	if _, err := st.UpdateAccount(context.Background(), "nope", "Whoever"); !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Fatalf("update missing error = %v, want ErrAccountNotFound", err)
	}
}

func TestCreateAdminAccount(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	if err := st.CreateAccount(ctx, wallet.Account{AccountID: "ops", Name: "Ops", Role: "admin"}); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	got, err := st.GetAccount(ctx, "ops")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Role != "admin" {
		t.Errorf("role = %q, want admin", got.Role)
	}
}

func TestCreateAccountInvalidRole(t *testing.T) {
	st := openTemp(t)
	err := st.CreateAccount(context.Background(), wallet.Account{AccountID: "x", Name: "X", Role: "root"})
	if !errors.Is(err, wallet.ErrInvalidRole) {
		t.Fatalf("error = %v, want ErrInvalidRole", err)
	}
}

func TestSetAccountRole(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mustCreate(t, st, "member-123", "Rina")

	updated, err := st.SetAccountRole(ctx, "member-123", "admin")
	if err != nil {
		t.Fatalf("set role: %v", err)
	}
	if updated.Role != "admin" {
		t.Errorf("returned role = %q, want admin", updated.Role)
	}
	got, err := st.GetAccount(ctx, "member-123")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Role != "admin" {
		t.Errorf("persisted role = %q, want admin", got.Role)
	}
}

func TestSetAccountRoleNotFound(t *testing.T) {
	st := openTemp(t)
	if _, err := st.SetAccountRole(context.Background(), "ghost", "admin"); !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Fatalf("error = %v, want ErrAccountNotFound", err)
	}
}

func TestSetAccountRoleInvalid(t *testing.T) {
	st := openTemp(t)
	mustCreate(t, st, "member-123", "Rina")
	if _, err := st.SetAccountRole(context.Background(), "member-123", "root"); !errors.Is(err, wallet.ErrInvalidRole) {
		t.Fatalf("error = %v, want ErrInvalidRole", err)
	}
}
