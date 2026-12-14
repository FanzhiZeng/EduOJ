// Command admin-reset recovers only the existing platform administrator.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"eduoj.local/backend/internal/accounts"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "需要交互终端")
		os.Exit(1)
	}
	defer tty.Close()
	state, dsn := os.Getenv("EDUOJ_BOOTSTRAP_DIR"), os.Getenv("EDUOJ_DATABASE_URL")
	if state == "" || dsn == "" || len(os.Args) != 1 {
		fmt.Fprintln(tty, "请使用 reset-admin.sh")
		os.Exit(1)
	}
	fmt.Fprintln(tty, "将重置 eduoj_admin 并撤销该账号的所有会话。输入 eduoj_admin 确认，其余输入取消。")
	answer, err := bufio.NewReader(tty).ReadString('\n')
	if err != nil || strings.TrimSpace(answer) != accounts.AdminName {
		fmt.Fprintln(tty, "已取消，密码未更改。")
		return
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		fmt.Fprintln(tty, "无法打开教学库。")
		os.Exit(1)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	password, err := accounts.RecoverAdmin(ctx, db)
	if err != nil {
		fmt.Fprintln(tty, "重置未确认。请核对管理员账号状态、数据库连接及迁移版本。")
		os.Exit(1)
	}
	if err = os.Remove(filepath.Join(state, "admin.pending")); err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(tty, "旧的初始密码已失效，待领取文件未能清理。")
	}
	if _, err = fmt.Fprintf(tty, "管理员账号：%s\n临时密码：%s\n仅显示本次，24 小时内登录并修改密码。\n", accounts.AdminName, password); err != nil {
		os.Exit(1)
	}
}
