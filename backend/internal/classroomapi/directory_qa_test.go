package classroomapi_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

func TestDirectoryValidationRestrictedAdminAndControllerHistoryQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()

	const adminPass = "DirQA-Admin-Secret-2026!"
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return adminPass, nil }); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("DirQA-User-Secret-2026!"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	var adminID, userID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username=$1", accounts.AdminName).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(username,email,display_name,password_hash)
		VALUES('zh_user','zh@example.test','张伟同学',$1) RETURNING id`, string(hash)).Scan(&userID); err != nil {
		t.Fatal(err)
	}

	h := (&classroomapi.Server{
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("d"), 32),
		Files:      storage.Courseware{Directory: t.TempDir()},
	}).Handler()

	call := func(token, method, path, body string, want int) (json.RawMessage, *http.Response) {
		t.Helper()
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, strings.NewReader(body))
		req.RemoteAddr = "198.51.100.50:44444"
		req.TLS = &tls.ConnectionState{}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		res := rec.Result()
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d body=%s", method, path, res.StatusCode, want, rec.Body.String())
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
			t.Fatalf("%s %s: decode error: %v", method, path, err)
		}
		return env.Data, res
	}

	login := func(username, password string) string {
		t.Helper()
		data, _ := call("", "POST", "/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, username, password), 200)
		var out struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
			t.Fatalf("missing token for %s", username)
		}
		return out.Token
	}

	adminTok := login(accounts.AdminName, adminPass)

	// 1. Rune boundary (160 CJK runes allowed = 480 bytes; 161 CJK runes rejected; NUL rejected) & no-store header.
	q160 := url.QueryEscape(strings.Repeat("测", 160))
	q161 := url.QueryEscape(strings.Repeat("测", 161))
	_, res := call(adminTok, "GET", "/admin/users?page=1&q="+q160, "", 200)
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	call(adminTok, "GET", "/admin/users?page=1&q="+q161, "", 400)
	call(adminTok, "GET", "/admin/users?page=1&q=abc%00def", "", 400)

	// 2. Password-resets path and page validation.
	for _, bad := range []string{
		"/admin/users/0/password-resets",
		"/admin/users/-5/password-resets",
		"/admin/users/abc/password-resets",
		fmt.Sprintf("/admin/users/%d/password-resets?page=0", userID),
		fmt.Sprintf("/admin/users/%d/password-resets?page=1&page=2", userID),
	} {
		call(adminTok, "GET", bad, "", 400)
	}

	// 3. Verify "ended" status covers BOTH replacement by a second reset and self password rotation without leaking secrets.
	r1Data, _ := call(adminTok, "POST", fmt.Sprintf("/admin/users/%d/reset-password", userID),
		fmt.Sprintf(`{"current_password":%q,"password_version":1}`, adminPass), 200)
	var r1 struct {
		Secret string `json:"temporary_password"`
	}
	_ = json.Unmarshal(r1Data, &r1)
	r2Data, _ := call(adminTok, "POST", fmt.Sprintf("/admin/users/%d/reset-password", userID),
		fmt.Sprintf(`{"current_password":%q,"password_version":2}`, adminPass), 200)
	var r2 struct {
		Secret string `json:"temporary_password"`
	}
	_ = json.Unmarshal(r2Data, &r2)

	// User completes rotation using r2 -> both reset rows are now "ended".
	uTok := login("zh_user", r2.Secret)
	call(uTok, "POST", "/me/password", fmt.Sprintf(`{"current_password":%q,"new_password":"DirQA-User-Rotated-2026!"}`, r2.Secret), 200)

	histRaw, _ := call(adminTok, "GET", fmt.Sprintf("/admin/users/%d/password-resets?page=999", userID), "", 200)
	if strings.Contains(string(histRaw), r1.Secret) || strings.Contains(string(histRaw), r2.Secret) {
		t.Fatal("password-resets history leaked temporary password")
	}
	var hist struct {
		Page  int `json:"page"`
		Total int `json:"total"`
		Items []struct {
			Actor  *string `json:"actor"`
			Status string  `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(histRaw, &hist); err != nil || hist.Page != 1 || hist.Total != 2 || len(hist.Items) != 2 {
		t.Fatalf("unexpected user reset history: %s", string(histRaw))
	}
	for _, it := range hist.Items {
		if it.Status != "ended" || it.Actor == nil || *it.Actor != accounts.AdminName {
			t.Fatalf("unexpected user reset entry: %+v", it)
		}
	}

	// 4. Controller recovery records actor=null, and restricted recovering admin MUST get 403 on directory & history endpoints.
	recSecret, err := accounts.RecoverAdmin(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	restrictedTok := login(accounts.AdminName, recSecret)
	call(restrictedTok, "GET", "/admin/users?page=1", "", 403)
	call(restrictedTok, "GET", fmt.Sprintf("/admin/users/%d/password-resets?page=1", adminID), "", 403)

	// After recovering admin sets a new password, history shows actor=null (controller recovery) and status=ended.
	const adminNewPass = "DirQA-Admin-Rotated-2026!"
	call(restrictedTok, "POST", "/me/password", fmt.Sprintf(`{"current_password":%q,"new_password":%q}`, recSecret, adminNewPass), 200)
	freshAdminTok := login(accounts.AdminName, adminNewPass)
	adminHistRaw, _ := call(freshAdminTok, "GET", fmt.Sprintf("/admin/users/%d/password-resets?page=1", adminID), "", 200)
	if strings.Contains(string(adminHistRaw), recSecret) {
		t.Fatal("admin reset history leaked controller recovery secret")
	}
	if err := json.Unmarshal(adminHistRaw, &hist); err != nil || hist.Total != 1 || len(hist.Items) != 1 || hist.Items[0].Actor != nil || hist.Items[0].Status != "ended" {
		t.Fatalf("unexpected controller recovery history: %s", string(adminHistRaw))
	}
}
