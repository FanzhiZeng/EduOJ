package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"time"

	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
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
	if err := teaching.Migrate(ctx, db); err != nil {
		log.Fatal(err)
	}
}
