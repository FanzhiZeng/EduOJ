package accounts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"

	"golang.org/x/crypto/bcrypt"
)

var ErrTarget = errors.New("账号不可重置或已发生变化")
var ErrOperator = errors.New("管理员身份验证失败")

// RecoverAdmin is for the controller only. A missing or disabled account must
// never be created, promoted or enabled by password recovery.
func RecoverAdmin(ctx context.Context, db *sql.DB) (string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(10837293)"); err != nil {
		return "", err
	}
	var id, version int64
	err = tx.QueryRowContext(ctx, "SELECT id,password_version FROM users WHERE username=$1 AND global_role='admin' AND is_active FOR UPDATE", AdminName).Scan(&id, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTarget
	}
	if err != nil {
		return "", err
	}
	return rotate(ctx, tx, nil, id, version, "admin")
}

func ResetUser(ctx context.Context, db *sql.DB, actor, actorVersion, target, version int64, current string) (string, error) {
	if target == actor || target <= 0 || version < 1 {
		return "", ErrTarget
	}
	var hash string
	err := db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=$1 AND is_active AND global_role='admin' AND password_version=$2", actor, actorVersion).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrOperator
	}
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
		return "", ErrOperator
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// Serialize with revocation or recovery while the reset commits.
	var valid int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM users u WHERE id=$1 AND is_active AND global_role='admin'
 AND password_version=$2 AND password_hash=$3 AND NOT EXISTS
 (SELECT 1 FROM account_password_resets WHERE user_id=u.id AND ended_at IS NULL) FOR SHARE`, actor, actorVersion, hash).Scan(&valid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrOperator
	}
	if err != nil {
		return "", err
	}
	return rotate(ctx, tx, actor, target, version, "user")
}

func rotate(ctx context.Context, tx *sql.Tx, actor any, target, version int64, role string) (string, error) {
	var entropy [24]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	secret := base64.RawURLEncoding.EncodeToString(entropy[:])
	hash, err := bcrypt.GenerateFromPassword([]byte(secret), 12)
	if err != nil {
		return "", err
	}
	var next int64
	err = tx.QueryRowContext(ctx, `UPDATE users SET password_hash=$1,password_version=password_version+1
 WHERE id=$2 AND global_role=$3 AND is_active AND password_version=$4 RETURNING password_version`, string(hash), target, role, version).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTarget
	}
	if err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE account_password_resets SET ended_at=now() WHERE user_id=$1 AND ended_at IS NULL", target); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO account_password_resets(user_id,actor_id) VALUES ($1,$2)", target, actor); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return secret, nil
}
