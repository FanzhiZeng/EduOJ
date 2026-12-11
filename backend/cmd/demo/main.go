// Command demo installs the classroom drafts after the owner account exists.
package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"os"
	"time"

	"eduoj.local/backend/internal/teaching/demo"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	owner := flag.String("owner", "", "existing username for both draft courses")
	flag.Parse()
	dsn := os.Getenv("EDUOJ_DATABASE_URL")
	if dsn == "" || *owner == "" {
		log.Fatal("set EDUOJ_DATABASE_URL and supply -owner")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err = demo.Install(ctx, db, *owner); err != nil {
		log.Fatal(err)
	}
}
