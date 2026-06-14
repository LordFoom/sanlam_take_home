// Command mint is the out-of-band token issuer. It provisions the account's role
// in the database (creating the account if needed) so the DB stays the source of
// truth for who is an admin, then prints a signed token that mirrors that role.
//
// Because minting requires the signing secret and database access, only an
// operator can run it — that is the trust boundary for granting admin.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/store/sqlite"
	"LordFoom/points-wallet/internal/wallet"
)

func main() {
	var (
		dbPath  = flag.String("db", "wallet.db", "path to the SQLite database file")
		secret  = flag.String("secret", os.Getenv("WALLET_SECRET"), "token signing secret (or WALLET_SECRET env)")
		ttl     = flag.Duration("token-ttl", time.Hour, "issued token lifetime")
		account = flag.String("account", "", "account id the token is for")
		role    = flag.String("role", "member", "role: member or admin")
		name    = flag.String("name", "", "account name, used only if the account must be created (defaults to the account id)")
	)
	flag.Parse()

	if *secret == "" {
		log.Fatal("a token secret is required (-secret or WALLET_SECRET)")
	}
	if *account == "" {
		log.Fatal("-account is required")
	}
	if !auth.Role(*role).Valid() {
		log.Fatalf("invalid role %q (member or admin)", *role)
	}

	store, err := sqlite.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer store.Close()

	if err := provisionRole(context.Background(), store, *account, *name, *role); err != nil {
		log.Fatalf("provision account: %v", err)
	}

	authn, err := auth.New(*secret, *ttl)
	if err != nil {
		log.Fatalf("auth: %v", err)
	}
	token, err := authn.Issue(auth.Principal{AccountID: *account, Role: auth.Role(*role)})
	if err != nil {
		log.Fatalf("issue token: %v", err)
	}
	fmt.Println(token)
}

// provisionRole ensures account exists with the requested role, creating it (with
// name, defaulting to the account id) or updating its role as needed.
func provisionRole(ctx context.Context, store *sqlite.Store, account, name, role string) error {
	acc, err := store.GetAccount(ctx, account)
	switch {
	case err == nil:
		if acc.Role != role {
			_, err := store.SetAccountRole(ctx, account, role)
			return err
		}
		return nil
	case errors.Is(err, wallet.ErrAccountNotFound):
		if name == "" {
			name = account
		}
		return store.CreateAccount(ctx, wallet.Account{AccountID: account, Name: name, Role: role})
	default:
		return err
	}
}
