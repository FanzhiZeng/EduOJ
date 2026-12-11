package accounts

import (
	"context"
	"database/sql"
	"errors"

	"golang.org/x/crypto/bcrypt"
)

const AdminName = "eduoj_admin"
const AdminEmail = "eduoj_admin@eduoj.invalid"

// EnsureAdmin creates the dedicated operator account once. Never elevate an
// existing ordinary account or overwrite credentials chosen after installation.
func EnsureAdmin(ctx context.Context, db *sql.DB, initial func() (string, error)) (string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(10837293)"); err != nil {
		return "", err
	}
	var name, role, hash string
	err = tx.QueryRowContext(ctx, "SELECT username,global_role,password_hash FROM users WHERE username=$1 OR email=$2 ORDER BY id LIMIT 1", AdminName, AdminEmail).Scan(&name, &role, &hash)
	switch {
	case err == nil:
		if name != AdminName || role != "admin" {
			return "", errors.New("reserved administrator identity already belongs to another account")
		}
	case errors.Is(err, sql.ErrNoRows):
		password, err := initial()
		if err != nil {
			return "", err
		}
		encoded, err := bcrypt.GenerateFromPassword([]byte(password), 12)
		if err != nil {
			return "", err
		}
		hash = string(encoded)
		_, err = tx.ExecContext(ctx, "INSERT INTO users(username,email,display_name,password_hash,global_role) VALUES ($1,$2,'平台管理员',$3,'admin')", AdminName, AdminEmail, hash)
		if err != nil {
			return "", err
		}
	default:
		return "", err
	}
	return hash, tx.Commit()
}
