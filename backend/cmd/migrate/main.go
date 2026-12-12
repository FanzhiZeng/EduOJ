package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"os"
	"time"

	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	check := flag.Bool("check", false, "read-only grade audit of a database at migration 010 or later")
	review := flag.Bool("review", false, "list unresolved migration decisions after 012 (read only)")
	flag.Parse()
	if *check && *review {
		log.Fatal("choose either --check or --review")
	}
	if flag.NArg() != 0 {
		log.Fatal("unexpected argument")
	}
	dsn := os.Getenv("EDUOJ_DATABASE_URL")
	if dsn == "" {
		log.Fatal("EDUOJ_DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if *review {
		if err := teaching.ReviewUpgrade(ctx, db, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *check {
		if err := teaching.CheckUpgrade(ctx, db, os.Stdout); err != nil {
			log.Fatal(err)
		}
		log.Print("grade snapshot check passed")
		return
	}
	if err := teaching.Migrate(ctx, db); err != nil {
		log.Fatal(err)
	}
}
