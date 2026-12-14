package classroomapi_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func openIsolatedResetLab(t *testing.T) (*sql.DB, *redis.Client) {
	t.Helper()
	ctx := context.Background()
	if dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR"); dir != "" {
		adminDB, err := sql.Open("pgx", "postgresql:///postgres?host="+dir+"&user=eduoj_test")
		if err != nil {
			t.Fatal(err)
		}
		dbName := fmt.Sprintf("eduoj_reset_qa_%d", time.Now().UnixNano())
		if _, err = adminDB.ExecContext(ctx, "CREATE DATABASE "+dbName); err != nil {
			adminDB.Close()
			t.Fatal(err)
		}
		db, err := sql.Open("pgx", "postgresql:///"+dbName+"?host="+dir+"&user=eduoj_test")
		if err != nil {
			_, _ = adminDB.ExecContext(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			adminDB.Close()
			t.Fatal(err)
		}
		cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 14})
		if err = cache.FlushDB(ctx).Err(); err != nil {
			cache.Close()
			db.Close()
			_, _ = adminDB.ExecContext(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			adminDB.Close()
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = cache.FlushDB(context.Background()).Err()
			_ = cache.Close()
			_ = db.Close()
			_, _ = adminDB.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			_ = adminDB.Close()
		})
		if err = teaching.Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		return db, cache
	}

	// The test clears Redis DB 14. Never accept an arbitrary operator DSN.
	t.Skip("run infra/ansible/test-m2a.sh with the disposable socket directory")
	return nil, nil
}

func TestPasswordResetSecurityConcurrencyAndRecoveryQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()

	node := func() http.Handler {
		return (&classroomapi.Server{
			DB:            db,
			Cache:         cache,
			SigningKey:    bytes.Repeat([]byte("r"), 32),
			Files:         storage.Courseware{Directory: t.TempDir()},
			CaseDirectory: t.TempDir(),
			FileServeMode: "direct",
		}).Handler()
	}
	nodeA, nodeB := node(), node()

	call := func(h http.Handler, ip, method, path, token string, body any, want int, cookie *http.Cookie) (json.RawMessage, *http.Response) {
		t.Helper()
		var buf []byte
		if body != nil {
			var err error
			buf, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, bytes.NewReader(buf))
		req.RemoteAddr = ip + ":45000"
		req.TLS = &tls.ConnectionState{}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		res := rec.Result()
		if res.StatusCode != want {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, res.StatusCode, want, rec.Body.String())
		}
		var env struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
			t.Fatalf("%s %s: invalid JSON envelope: %v", method, path, err)
		}
		return env.Data, res
	}

	insertUser := func(username, email, password, role string, active bool) int64 {
		t.Helper()
		hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
		if err != nil {
			t.Fatal(err)
		}
		var uid int64
		err = db.QueryRowContext(ctx, `INSERT INTO users(username,email,password_hash,display_name,global_role,is_active)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, username, email, string(hash), username, role, active).Scan(&uid)
		if err != nil {
			t.Fatal(err)
		}
		return uid
	}

	login := func(h http.Handler, ip, username, password string, want int) (string, *http.Cookie) {
		t.Helper()
		data, res := call(h, ip, "POST", "/auth/login", "", map[string]string{
			"login": username, "password": password,
		}, want, nil)
		if want != 200 {
			return "", nil
		}
		var out struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
			t.Fatalf("login missing token: %s", string(data))
		}
		var refreshCookie *http.Cookie
		for _, c := range res.Cookies() {
			if c.Name == "__Host-eduoj_refresh" {
				refreshCookie = c
			}
		}
		if refreshCookie == nil {
			t.Fatal("missing refresh cookie on login")
		}
		return out.Token, refreshCookie
	}

	// 1. Seed primary admin via EnsureAdmin, plus a second admin, a disabled user, and two ordinary users.
	const adminPass = "Admin-Pass-Initial-2026!"
	const admin2Pass = "Admin2-Pass-Initial-2026!"
	const userPass = "Student-Pass-Initial-2026!"
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return adminPass, nil }); err != nil {
		t.Fatal(err)
	}
	admin2ID := insertUser("second_admin", "second_admin@example.test", admin2Pass, "admin", true)
	disabledID := insertUser("disabled_user", "disabled@example.test", userPass, "user", false)
	studentID := insertUser("qa_student", "qa_student@example.test", userPass, "user", true)
	raceUserID := insertUser("qa_race_user", "qa_race@example.test", userPass, "user", true)

	adminTok, _ := login(nodeA, "198.51.100.1", accounts.AdminName, adminPass, 200)
	admin2Tok, _ := login(nodeB, "198.51.100.2", "second_admin", admin2Pass, 200)

	// 2. Web reset MUST reject: second admin (409), disabled user (409 + stays disabled),
	// unknown user (409), bad version / empty / >72B password / unknown JSON fields (400).
	call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(admin2ID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 1}, 409, nil)
	call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(disabledID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 1}, 409, nil)
	var stillDisabled bool
	if err := db.QueryRowContext(ctx, "SELECT NOT is_active FROM users WHERE id=$1", disabledID).Scan(&stillDisabled); err != nil || !stillDisabled {
		t.Fatal("reset attempt must never re-enable a disabled user")
	}
	call(nodeA, "198.51.100.1", "POST", "/admin/users/999999/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 1}, 409, nil)
	call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 0}, 400, nil)
	call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": "", "password_version": 1}, 400, nil)
	call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": strings.Repeat("x", 73), "password_version": 1}, 400, nil)
	call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 1, "global_role": "admin"}, 400, nil)

	// Flush rate-limit bucket for primary admin so subsequent functional checks start clean.
	_ = cache.FlushDB(ctx).Err()
	// Re-login after FlushDB (sessions live in Redis).
	adminTok, _ = login(nodeA, "198.51.100.1", accounts.AdminName, adminPass, 200)
	admin2Tok, _ = login(nodeB, "198.51.100.2", "second_admin", admin2Pass, 200)

	// 3. Concurrent duplicate reset race: two admins with the same password_version race on qa_race_user.
	// Strictly ONE must win (200) and ONE must fail with 409; only the winner's temporary password works.
	start := make(chan struct{})
	type raceResult struct {
		status int
		secret string
	}
	results := make([]raceResult, 2)
	var wg sync.WaitGroup
	runRace := func(idx int, h http.Handler, ip, tok, pass string) {
		defer wg.Done()
		<-start
		body, _ := json.Marshal(map[string]any{"current_password": pass, "password_version": 1})
		req := httptest.NewRequest("POST", "https://192.168.3.210/api/v1/admin/users/"+strconv.FormatInt(raceUserID, 10)+"/reset-password", bytes.NewReader(body))
		req.RemoteAddr = ip + ":45001"
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var env struct {
			Data struct {
				Secret string `json:"temporary_password"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		results[idx] = raceResult{status: rec.Code, secret: env.Data.Secret}
	}
	wg.Add(2)
	go runRace(0, nodeA, "198.51.100.1", adminTok, adminPass)
	go runRace(1, nodeB, "198.51.100.2", admin2Tok, admin2Pass)
	close(start)
	wg.Wait()

	wins, conflicts := 0, 0
	var winningSecret string
	for _, r := range results {
		switch r.status {
		case 200:
			wins++
			winningSecret = r.secret
		case 409:
			conflicts++
		default:
			t.Fatalf("unexpected concurrent reset status: %d", r.status)
		}
	}
	if wins != 1 || conflicts != 1 || len(winningSecret) != 32 {
		t.Fatalf("expected 1 win (200) and 1 conflict (409), got %+v", results)
	}
	var openResets int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM account_password_resets WHERE user_id=$1 AND ended_at IS NULL", raceUserID).Scan(&openResets); err != nil || openResets != 1 {
		t.Fatalf("expected exactly 1 open reset record, got %d (err=%v)", openResets, err)
	}
	// Winner's secret logs in as restricted session.
	raceTok, raceCookie := login(nodeA, "198.51.100.10", "qa_race_user", winningSecret, 200)
	// Refresh on restricted session returns 200, but refreshed JWT remains strictly restricted.
	refData, _ := call(nodeB, "198.51.100.10", "POST", "/auth/refresh", "", nil, 200, raceCookie)
	var refOut struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(refData, &refOut); err != nil || refOut.Token == "" {
		t.Fatal("missing refreshed token")
	}
	call(nodeA, "198.51.100.10", "GET", "/courses", refOut.Token, nil, 403, nil)
	call(nodeB, "198.51.100.10", "PATCH", "/me", refOut.Token, map[string]string{"display_name": "nope"}, 403, nil)
	call(nodeA, "198.51.100.10", "POST", "/admin/password", refOut.Token, map[string]string{
		"current_password": winningSecret, "new_password": "Should-Be-Blocked-2026!",
	}, 403, nil)
	// Restricted session can still log out cleanly, immediately invalidating its JWT.
	call(nodeB, "198.51.100.10", "POST", "/auth/logout", "", nil, 200, raceCookie)
	call(nodeA, "198.51.100.10", "GET", "/me", raceTok, nil, 401, nil)
	call(nodeB, "198.51.100.10", "GET", "/me", refOut.Token, nil, 401, nil)

	// 4. Repeat reset supersedes the first temporary password and closes its audit row;
	// then multi-device temporary logins are all revoked when one device sets a new password.
	reset1Data, reset1Res := call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 1}, 200, nil)
	if cc := reset1Res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("reset response must set Cache-Control: no-store, got %q", cc)
	}
	var receipt1 struct {
		Secret string `json:"temporary_password"`
	}
	if err := json.Unmarshal(reset1Data, &receipt1); err != nil || len(receipt1.Secret) != 32 {
		t.Fatal("bad reset1 receipt")
	}
	temp1Tok, temp1Cookie := login(nodeA, "198.51.100.20", "qa_student", receipt1.Secret, 200)

	// Issue second reset with updated password_version=2.
	reset2Data, _ := call(nodeB, "198.51.100.2", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", admin2Tok,
		map[string]any{"current_password": admin2Pass, "password_version": 2}, 200, nil)
	var receipt2 struct {
		Secret string `json:"temporary_password"`
	}
	if err := json.Unmarshal(reset2Data, &receipt2); err != nil || len(receipt2.Secret) != 32 || receipt2.Secret == receipt1.Secret {
		t.Fatal("bad reset2 receipt")
	}
	// First temporary password and session are immediately invalidated.
	call(nodeB, "198.51.100.20", "GET", "/me", temp1Tok, nil, 401, nil)
	call(nodeA, "198.51.100.20", "POST", "/auth/refresh", "", nil, 401, temp1Cookie)
	login(nodeB, "198.51.100.20", "qa_student", receipt1.Secret, 401)
	var closedCount, activeCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE ended_at IS NOT NULL), count(*) FILTER (WHERE ended_at IS NULL)
		FROM account_password_resets WHERE user_id=$1`, studentID).Scan(&closedCount, &activeCount); err != nil || closedCount != 1 || activeCount != 1 {
		t.Fatalf("expected 1 closed and 1 active reset row, got closed=%d active=%d err=%v", closedCount, activeCount, err)
	}

	// Log in on two devices with receipt2, then change password on device 1 -> device 2 immediately invalidated.
	dev1Tok, _ := login(nodeA, "198.51.100.21", "qa_student", receipt2.Secret, 200)
	dev2Tok, dev2Cookie := login(nodeB, "198.51.100.22", "qa_student", receipt2.Secret, 200)
	const studentNewPass = "Student-Brand-New-2026!"
	call(nodeA, "198.51.100.21", "POST", "/me/password", dev1Tok, map[string]string{
		"current_password": receipt2.Secret, "new_password": studentNewPass,
	}, 200, nil)
	call(nodeB, "198.51.100.22", "GET", "/me", dev2Tok, nil, 401, nil)
	call(nodeA, "198.51.100.22", "POST", "/auth/refresh", "", nil, 401, dev2Cookie)
	finalTok, _ := login(nodeB, "198.51.100.21", "qa_student", studentNewPass, 200)
	finalMe, _ := call(nodeA, "198.51.100.21", "GET", "/me", finalTok, nil, 200, nil)
	if bytes.Contains(finalMe, []byte("must_change_password")) {
		t.Fatalf("must_change_password must clear after rotation, got %s", string(finalMe))
	}

	// 5. Expiry boundary (>24h): once expired, existing restricted JWT cannot call /me, /me/password, or /auth/refresh.
	reset3Data, _ := call(nodeA, "198.51.100.1", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", adminTok,
		map[string]any{"current_password": adminPass, "password_version": 4}, 200, nil)
	var receipt3 struct {
		Secret string `json:"temporary_password"`
	}
	_ = json.Unmarshal(reset3Data, &receipt3)
	expTok, expCookie := login(nodeA, "198.51.100.23", "qa_student", receipt3.Secret, 200)
	if _, err := db.ExecContext(ctx, "UPDATE account_password_resets SET expires_at=now()-interval '1 second' WHERE user_id=$1 AND ended_at IS NULL", studentID); err != nil {
		t.Fatal(err)
	}
	call(nodeB, "198.51.100.23", "GET", "/me", expTok, nil, 401, nil)
	call(nodeA, "198.51.100.23", "POST", "/me/password", expTok, map[string]string{
		"current_password": receipt3.Secret, "new_password": "Too-Late-Password-2026!",
	}, 401, nil)
	call(nodeB, "198.51.100.23", "POST", "/auth/refresh", "", nil, 401, expCookie)
	login(nodeA, "198.51.100.23", "qa_student", receipt3.Secret, 401)

	// 6. Controller RecoverAdmin: repeat recovery closes previous pending reset, revokes operator session,
	// blocks /admin/password and /admin/users/{id}/reset-password while restricted, and refuses disabled admin.
	rec1, err := accounts.RecoverAdmin(ctx, db)
	if err != nil || len(rec1) != 32 {
		t.Fatalf("RecoverAdmin #1 failed: err=%v len=%d", err, len(rec1))
	}
	call(nodeB, "198.51.100.1", "GET", "/me", adminTok, nil, 401, nil)
	rec1Tok, _ := login(nodeA, "198.51.100.30", accounts.AdminName, rec1, 200)
	// Restricted recovering admin cannot call /admin/password or reset users.
	call(nodeB, "198.51.100.30", "POST", "/admin/password", rec1Tok, map[string]string{
		"current_password": rec1, "new_password": "Admin-Recovered-New-2026!",
	}, 403, nil)
	call(nodeA, "198.51.100.30", "POST", "/admin/users/"+strconv.FormatInt(studentID, 10)+"/reset-password", rec1Tok,
		map[string]any{"current_password": rec1, "password_version": 5}, 403, nil)
	// Direct ResetUser call from a restricted admin must also be rejected at the accounts layer.
	if _, err := accounts.ResetUser(ctx, db, 1, 2, studentID, 5, rec1); !errors.Is(err, accounts.ErrOperator) {
		t.Fatalf("accounts.ResetUser should reject restricted operator, got %v", err)
	}

	// Second RecoverAdmin supersedes rec1.
	rec2, err := accounts.RecoverAdmin(ctx, db)
	if err != nil || len(rec2) != 32 || rec2 == rec1 {
		t.Fatalf("RecoverAdmin #2 failed: err=%v", err)
	}
	call(nodeB, "198.51.100.30", "GET", "/me", rec1Tok, nil, 401, nil)
	login(nodeA, "198.51.100.30", accounts.AdminName, rec1, 401)
	rec2Tok, _ := login(nodeB, "198.51.100.31", accounts.AdminName, rec2, 200)
	// Recovering admin completes mandatory password change via /me/password.
	const recoveredAdminPass = "Admin-Recovered-Final-2026!"
	call(nodeA, "198.51.100.31", "POST", "/me/password", rec2Tok, map[string]string{
		"current_password": rec2, "new_password": recoveredAdminPass,
	}, 200, nil)
	// Verify disabled eduoj_admin is NEVER re-enabled by RecoverAdmin.
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_active=false WHERE username=$1", accounts.AdminName); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.RecoverAdmin(ctx, db); !errors.Is(err, accounts.ErrTarget) {
		t.Fatalf("RecoverAdmin must reject disabled admin with ErrTarget, got %v", err)
	}
	var adminActive bool
	if err := db.QueryRowContext(ctx, "SELECT is_active FROM users WHERE username=$1", accounts.AdminName).Scan(&adminActive); err != nil || adminActive {
		t.Fatal("RecoverAdmin must not re-enable disabled eduoj_admin")
	}
}
