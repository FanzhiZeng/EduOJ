// Command admin-init is run on the controller after a successful web deployment.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"eduoj.local/backend/internal/accounts"
	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

func pendingPassword(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		return string(b), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	value := base64.RawURLEncoding.EncodeToString(entropy[:])
	tmp, err := os.CreateTemp(filepath.Dir(path), ".admin-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(value)
	if err = errors.Join(writeErr, tmp.Sync(), tmp.Close()); err != nil {
		return "", err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return value, nil
}

func run() error {
	state := os.Getenv("EDUOJ_BOOTSTRAP_DIR")
	dsn := os.Getenv("EDUOJ_DATABASE_URL")
	if state == "" || dsn == "" {
		return errors.New("missing bootstrap directory or database URL")
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		return err
	}
	if err := os.Chmod(state, 0700); err != nil {
		return err
	}
	path := filepath.Join(state, "admin.pending")
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	hash, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return pendingPassword(path) })
	if err != nil {
		return err
	}
	pending, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), pending) != nil {
		return os.Remove(path)
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fmt.Println("eduoj_admin 已初始化。请在交互终端运行 bash infra/ansible/show-admin.sh 领取初始密码。")
		return nil
	}
	defer tty.Close()
	if _, err = fmt.Fprintf(tty, "\n管理员账号：%s\n初始密码：%s\n登录后可在管理员后台修改密码。请保存密码，然后按回车确认领取。\n", accounts.AdminName, pending); err != nil {
		return err
	}
	if _, err = bufio.NewReader(tty).ReadString('\n'); err != nil {
		return errors.New("password delivery interrupted; rerun show-admin.sh in a terminal")
	}
	return os.Remove(path)
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
