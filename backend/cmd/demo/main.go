// Command demo installs the classroom drafts after the owner account exists.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"golang.org/x/crypto/bcrypt"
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
	if password := os.Getenv("EDUOJ_BOOTSTRAP_PASSWORD"); password != "" {
		if err = bootstrap(ctx, db, *owner, password); err != nil {
			log.Fatal(err)
		}
	}
	if err = demo.Install(ctx, db, *owner); err != nil {
		log.Fatal(err)
	}
}

func bootstrap(ctx context.Context, db *sql.DB, owner, password string) error {
	var old string
	err := db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE username=$1", owner).Scan(&old)
	if err == nil {
		if bcrypt.CompareHashAndPassword([]byte(old), []byte(password)) != nil {
			return errors.New("bootstrap account already exists with other credentials")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO users(username,email,display_name,password_hash) VALUES ($1,$2,'示例课教师',$3)", owner, owner+"@eduoj.invalid", string(hash))
	return err
}
