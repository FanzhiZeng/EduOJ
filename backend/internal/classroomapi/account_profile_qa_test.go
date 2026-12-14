package classroomapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
)

func TestAccountProfileAndPasswordSecurityQA(t *testing.T) {
	dsn, redisAddr := os.Getenv("EDUOJ_TEST_DSN"), os.Getenv("EDUOJ_TEST_REDIS")
	if dsn == "" || redisAddr == "" {
		t.Skip("set EDUOJ_TEST_DSN and EDUOJ_TEST_REDIS to run isolated account security QA")
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Network: "unix", Addr: redisAddr})
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return "admin-init-pass-1234", nil }); err != nil {
		t.Fatal(err)
	}

	srv := &classroomapi.Server{
		DB:         db,
		Cache:      rdb,
		Files:      storage.Courseware{Directory: t.TempDir()},
		SigningKey: []byte("qa-account-security-signing-key-32b"),
	}
	h := srv.Handler()

	call := func(method, path, token string, body any, want int, cookie *http.Cookie) (json.RawMessage, []*http.Cookie) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got HTTP %d want %d body=%s", method, path, rec.Code, want, rec.Body.String())
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		return env.Data, rec.Result().Cookies()
	}

	login := func(user, pass string, want int) (string, *http.Cookie) {
		t.Helper()
		data, cookies := call("POST", "/auth/login", "", map[string]string{"login": user, "password": pass}, want, nil)
		if want != 200 {
			return "", nil
		}
		var tok struct {
			Access string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &tok); err != nil || tok.Access == "" {
			t.Fatalf("missing access token: %s", data)
		}
		if len(cookies) == 0 {
			t.Fatal("missing session cookie")
		}
		return tok.Access, cookies[0]
	}

	signup := func(name, pass string) (string, *http.Cookie) {
		t.Helper()
		call("POST", "/auth/register", "", map[string]string{"username": name, "email": name + "@qa.invalid", "password": pass}, 201, nil)
		return login(name, pass, 200)
	}

	const oldPass = "qa-student-pass-123"
	const newPass = "qa-student-new-pass-456"
	stuA1, cookieA1 := signup("qa_prof_a", oldPass)
	stuA2, cookieA2 := login("qa_prof_a", oldPass, 200)
	stuB, _ := signup("qa_prof_b", oldPass)

	// 1. Profile PATCH rejects unknown fields (other user id / role / login identifiers / active flag) and control chars / length > 80.
	badPayloads := []map[string]any{
		{"display_name": "合法", "id": 1},
		{"display_name": "合法", "user_id": 1},
		{"display_name": "合法", "global_role": "admin"},
		{"display_name": "合法", "role": "teacher"},
		{"display_name": "合法", "username": "hacked"},
		{"display_name": "合法", "email": "hack@qa.invalid"},
		{"display_name": "合法", "is_active": false},
		{"display_name": "换行\n攻击"},
		{"display_name": "空字节\x00攻击"},
		{"display_name": "制表\t字符"},
		{"display_name": strings.Repeat("名", 81)},
	}
	for _, payload := range badPayloads {
		call("PATCH", "/me", stuA1, payload, 400, nil)
	}

	// Exactly 80 runes succeeds and does not alter another account.
	exact80 := strings.Repeat("名", 80)
	call("PATCH", "/me", stuA1, map[string]string{"display_name": " " + exact80 + " "}, 200, nil)

	var nameA, roleA, nameB string
	if err := db.QueryRowContext(ctx, "SELECT display_name,global_role FROM users WHERE username='qa_prof_a'").Scan(&nameA, &roleA); err != nil {
		t.Fatal(err)
	}
	if nameA != exact80 || roleA != "user" {
		t.Fatalf("unexpected qa_prof_a state: nameLen=%d role=%s", len([]rune(nameA)), roleA)
	}
	if err := db.QueryRowContext(ctx, "SELECT display_name FROM users WHERE username='qa_prof_b'").Scan(&nameB); err != nil {
		t.Fatal(err)
	}
	if nameB != "qa_prof_b" {
		t.Fatalf("qa_prof_b was unexpectedly modified: %q", nameB)
	}

	// 2. Ordinary user is denied on legacy /admin/password.
	call("POST", "/admin/password", stuA1, map[string]string{"current_password": oldPass, "new_password": newPass}, 403, nil)

	// 3. Self-service /me/password validation and session revocation across all devices.
	call("POST", "/me/password", "", map[string]string{"current_password": oldPass, "new_password": newPass}, 401, nil)
	call("POST", "/me/password", stuA1, map[string]string{"current_password": oldPass, "new_password": "short11byte"}, 400, nil)
	call("POST", "/me/password", stuA1, map[string]string{"current_password": oldPass, "new_password": strings.Repeat("a", 73)}, 400, nil)
	call("POST", "/me/password", stuA1, map[string]string{"current_password": oldPass, "new_password": oldPass}, 400, nil)
	call("POST", "/me/password", stuA1, map[string]string{"current_password": "wrong-current-pass", "new_password": newPass}, 403, nil)

	_, cleared := call("POST", "/me/password", stuA1, map[string]string{"current_password": oldPass, "new_password": newPass}, 200, cookieA1)
	if len(cleared) == 0 || cleared[0].MaxAge >= 0 {
		t.Fatalf("expected session cookie to be cleared after password rotation, got %+v", cleared)
	}

	// Both devices' access tokens and refresh cookies for qa_prof_a are immediately invalid.
	call("GET", "/me", stuA1, nil, 401, nil)
	call("GET", "/me", stuA2, nil, 401, nil)
	call("POST", "/auth/refresh", "", nil, 401, cookieA1)
	call("POST", "/auth/refresh", "", nil, 401, cookieA2)

	// Old password fails; new password works; unrelated user qa_prof_b remains unaffected.
	login("qa_prof_a", oldPass, 401)
	stuAFresh, _ := login("qa_prof_a", newPass, 200)
	call("GET", "/me", stuAFresh, nil, 200, nil)
	call("GET", "/me", stuB, nil, 200, nil)
}
