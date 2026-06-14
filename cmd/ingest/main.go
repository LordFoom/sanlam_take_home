// Command ingest applies a CSV batch of transactions to the wallet and prints a
// summary. Reprocessing the same file is safe: already-applied refs are reported
// as duplicates and never double-counted.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"LordFoom/points-wallet/internal/ingest"
	"LordFoom/points-wallet/internal/store/sqlite"
)

func main() {
	var (
		dbPath = flag.String("db", "wallet.db", "path to the SQLite database file")
		file   = flag.String("file", "", "CSV file to ingest (default: stdin)")
	)
	flag.Parse()

	store, err := sqlite.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer store.Close()

	in := os.Stdin
	if *file != "" {
		f, err := os.Open(*file)
		if err != nil {
			log.Fatalf("open %s: %v", *file, err)
		}
		defer f.Close()
		in = f
	}

	summary, err := ingest.Process(context.Background(), in, store)
	if err != nil {
		log.Fatalf("ingest: %v", err)
	}

	out, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		log.Fatalf("encode summary: %v", err)
	}
	fmt.Println(string(out))
}
