// Command server runs the loyalty points wallet HTTP API.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"LordFoom/points-wallet/internal/auth"
	"LordFoom/points-wallet/internal/httpapi"
	"LordFoom/points-wallet/internal/store/sqlite"
)

func main() {
	var (
		dbPath = flag.String("db", "wallet.db", "path to the SQLite database file")
		addr   = flag.String("addr", ":8080", "HTTP listen address")
		secret = flag.String("secret", os.Getenv("WALLET_SECRET"), "token signing secret (or WALLET_SECRET env)")
		ttl    = flag.Duration("token-ttl", time.Hour, "issued token lifetime (informational; tokens are minted separately)")
	)
	flag.Parse()

	if *secret == "" {
		log.Fatal("a token secret is required (-secret or WALLET_SECRET)")
	}

	store, err := sqlite.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer store.Close()

	authn, err := auth.New(*secret, *ttl)
	if err != nil {
		log.Fatalf("auth: %v", err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.NewServer(store, authn, auth.StaticAuthorizer{}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	go func() {
		log.Printf("listening on %s (db=%s)", *addr, *dbPath)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
