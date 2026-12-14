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
	"eduoj.local/backend/internal/monitor"
	"eduoj.local/backend/internal/storage"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestAdminCoursesAndClusterStatusEdgeCasesQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()

	const adminPass = "P2QA-Admin-Secret-2026!"
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return adminPass, nil }); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("P2QA-User-Secret-2026!"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	var disabledTeacherID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,is_active)
		VALUES('retired_t','retired@example.test','停用教师',$1,false) RETURNING id`, string(hash)).Scan(&disabledTeacherID); err != nil {
		t.Fatal(err)
	}
	var orphanCourseID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO courses(slug,title,created_by,visibility,enrollment_mode,learning_open)
		VALUES('orphan-course','无在用教师课',1,'private','manual',false) RETURNING id`).Scan(&orphanCourseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO course_members(course_id,user_id,role) VALUES($1,$2,'teacher')`, orphanCourseID, disabledTeacherID); err != nil {
		t.Fatal(err)
	}

	makeHandler := func(mon *monitor.Monitor) http.Handler {
		return (&classroomapi.Server{
			Monitor:    mon,
			DB:         db,
			Cache:      cache,
			SigningKey: bytes.Repeat([]byte("p"), 32),
			Files:      storage.Courseware{Directory: t.TempDir()},
		}).Handler()
	}

	call := func(h http.Handler, token, method, path, body string, want int) (json.RawMessage, *http.Response) {
		t.Helper()
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, strings.NewReader(body))
		req.RemoteAddr = "198.51.100.60:45100"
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

	hNoMon := makeHandler(nil)
	loginRaw, _ := call(hNoMon, "", "POST", "/auth/login",
		fmt.Sprintf(`{"login":%q,"password":%q}`, accounts.AdminName, adminPass), 200)
	var tok struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(loginRaw, &tok); err != nil || tok.Token == "" {
		t.Fatal("missing admin token")
	}

	// 1. GET /admin/status returns 503 cleanly when Monitor is not configured or Redis read fails.
	call(hNoMon, tok.Token, "GET", "/admin/status", "", 503)
	offlineCache := redis.NewClient(&redis.Options{Network: "unix", Addr: t.TempDir() + "/missing.sock"})
	defer offlineCache.Close()
	hOfflineMon := makeHandler(monitor.New(db, offlineCache, "vm2", "vm2,vm3"))
	call(hOfflineMon, tok.Token, "GET", "/admin/status", "", 503)

	// 2. GET /admin/courses enforces 160-rune CJK limit, returns empty teachers array for course with only disabled teacher,
	//    and sets Cache-Control: no-store.
	q160 := url.QueryEscape(strings.Repeat("课", 160))
	q161 := url.QueryEscape(strings.Repeat("课", 161))
	_, res := call(hNoMon, tok.Token, "GET", "/admin/courses?q="+q160, "", 200)
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	call(hNoMon, tok.Token, "GET", "/admin/courses?q="+q161, "", 400)
	call(hNoMon, tok.Token, "GET", "/admin/courses?sole_teacher_id=0", "", 400)
	call(hNoMon, tok.Token, "GET", "/admin/courses?sole_teacher_id=abc", "", 400)

	raw, _ := call(hNoMon, tok.Token, "GET", "/admin/courses?q=orphan-course", "", 200)
	var list struct {
		Total int `json:"total"`
		Items []struct {
			Slug         string `json:"slug"`
			StudentCount int    `json:"student_count"`
			Teachers     []any  `json:"teachers"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil || list.Total != 1 || len(list.Items) != 1 || list.Items[0].Teachers == nil || len(list.Items[0].Teachers) != 0 {
		t.Fatalf("expected 1 course with empty non-null teachers list, got %s", string(raw))
	}
}
