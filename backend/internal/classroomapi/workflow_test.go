package classroomapi_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/judge"
	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	"eduoj.local/backend/internal/teaching/demo"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

func TestTeachingHTTPWorkflow(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run infra/ansible/test-m2a.sh")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_m2a_http?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 1})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	caseDir := t.TempDir()
	demoFiles, err := fs.Sub(demo.Content, "testcases")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(caseDir, demoFiles); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(caseDir, "imports"), 0750); err != nil {
		t.Fatal(err)
	}
	node := func() http.Handler {
		return (&classroomapi.Server{DB: db, Cache: cache, CaseDirectory: caseDir, SigningKey: bytes.Repeat([]byte("t"), 32)}).Handler()
	}
	a, b := node(), node()
	remote := "192.0.2.1:43210"
	call := func(h http.Handler, method, path, token string, body any, want int, cookie *http.Cookie) (json.RawMessage, []*http.Cookie) {
		t.Helper()
		buf, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, bytes.NewReader(buf))
		req.RemoteAddr = remote
		req.TLS = &tls.ConnectionState{}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var data struct{ Data json.RawMessage }
		if err = json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data.Data, w.Result().Cookies()
	}
	const password = "integration-fixture-only"
	signup := func(name string) (string, *http.Cookie) {
		t.Helper()
		call(a, "POST", "/auth/register", "", map[string]string{"username": name, "email": name + "@example.invalid", "password": password}, 201, nil)
		result, cookies := call(b, "POST", "/auth/login", "", map[string]string{"login": name, "password": password}, 200, nil)
		var data struct {
			Token string `json:"access_token"`
		}
		if err = json.Unmarshal(result, &data); err != nil {
			t.Fatal(err)
		}
		if data.Token == "" || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
			t.Fatal("missing protected session")
		}
		return data.Token, cookies[0]
	}
	teacher, _ := signup("teacher")
	const firstPass = "initial-test-password-only"
	_, err = accounts.EnsureAdmin(ctx, db, func() (string, error) { return firstPass, nil })
	if err != nil {
		t.Fatal(err)
	}
	loginAdmin := func(pass string, want int) (string, []*http.Cookie) {
		data, cookies := call(a, "POST", "/auth/login", "", map[string]string{"login": accounts.AdminName, "password": pass}, want, nil)
		if want == 200 {
			var v struct {
				Token string `json:"access_token"`
			}
			if err := json.Unmarshal(data, &v); err != nil {
				t.Fatal(err)
			}
			return v.Token, cookies
		}
		return "", cookies
	}
	old, oldCookies := loginAdmin(firstPass, 200)
	second, _ := loginAdmin(firstPass, 200)
	const newPass = "changed-test-password-only"
	change := map[string]string{"current_password": firstPass, "new_password": newPass}
	call(a, "POST", "/admin/password", teacher, change, 403, nil)
	call(b, "POST", "/admin/password", old, map[string]string{"current_password": "wrong", "new_password": newPass}, 403, nil)
	call(b, "POST", "/admin/password", old, change, 200, nil)
	call(a, "GET", "/me", second, nil, 401, nil)
	call(a, "POST", "/auth/refresh", "", nil, 401, oldCookies[0])
	_, err = accounts.EnsureAdmin(ctx, db, func() (string, error) { t.Fatal("redeploy tried to reset administrator password"); return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	loginAdmin(firstPass, 401)
	loginAdmin(newPass, 200)

	student, session := signup("student")
	other, otherSession := signup("other")
	call(a, "PATCH", "/me", "", map[string]string{"display_name": "X"}, 401, nil)
	call(a, "PATCH", "/me", other, map[string]string{"display_name": "X", "global_role": "admin"}, 400, nil)
	call(a, "PATCH", "/me", other, map[string]string{"display_name": "   "}, 400, nil)
	call(a, "PATCH", "/me", other, map[string]string{"display_name": "  新名称  "}, 200, nil)
	profile, _ := call(b, "GET", "/me", other, nil, 200, nil)
	var updated struct {
		Name string `json:"display_name"`
	}
	if json.Unmarshal(profile, &updated) != nil || updated.Name != "新名称" {
		t.Fatal("profile not updated across nodes")
	}
	call(a, "PATCH", "/me", other, map[string]string{"display_name": "other"}, 200, nil)
	if err = demo.Install(ctx, db, "teacher"); err != nil {
		t.Fatal(err)
	}
	var course, exercise string
	if err = db.QueryRowContext(ctx, "SELECT c.id,e.id FROM courses c JOIN exercises e ON e.course_id=c.id WHERE c.slug='python-intro'").Scan(&course, &exercise); err != nil {
		t.Fatal(err)
	}
	cp := "/courses/" + course
	if _, err = db.ExecContext(ctx, "UPDATE courses SET visibility='public',enrollment_mode='self' WHERE id=$1", course); err != nil {
		t.Fatal(err)
	}
	call(a, "POST", cp+"/publish", student, nil, 410, nil)
	access := map[string]any{"learning_open": true, "revision": 1}
	call(a, "PATCH", cp+"/learning-access", student, access, 403, nil)
	call(b, "PATCH", cp+"/learning-access", teacher, access, 200, nil)
	if _, err = db.ExecContext(ctx, "UPDATE lessons SET is_published=true,is_visible=true,asset_visible=true WHERE course_id=$1", course); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE exercises SET is_published=true,is_visible=true WHERE id=$1", exercise); err != nil {
		t.Fatal(err)
	}
	call(a, "POST", cp+"/join", student, nil, 200, nil)
	call(b, "POST", cp+"/join", other, nil, 200, nil)
	edit := map[string]any{"title": "结果说明", "content_md": "先看判定，再看每个测试点。", "is_visible": false}
	call(a, "POST", cp+"/lessons", student, edit, 403, nil)
	call(a, "POST", cp+"/lessons", teacher, map[string]string{"title": "bad\x00title", "content_md": "text"}, 400, nil)
	raw := bytes.NewReader([]byte("{\"title\":\"\xff\",\"content_md\":\"text\"}"))
	req := httptest.NewRequest("POST", "https://192.168.3.210/api/v1"+cp+"/lessons", raw)
	req.Header.Set("Authorization", "Bearer "+teacher)
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid UTF-8 lesson request: got %d, want 400", rec.Code)
	}
	added, _ := call(a, "POST", cp+"/lessons", teacher, edit, 201, nil)
	var lesson struct {
		ID       json.Number
		Revision int64
	}
	if err = json.Unmarshal(added, &lesson); err != nil {
		t.Fatal(err)
	}
	visible, _ := call(b, "GET", cp, student, nil, 200, nil)
	if bytes.Contains(visible, []byte("结果说明")) {
		t.Fatal("draft leaked")
	}
	edit["is_visible"] = true
	edit["course_revision"] = 2
	edit["asset_visible"] = true
	edit["revision"] = lesson.Revision
	lp := cp + "/lessons/" + lesson.ID.String()
	call(b, "PUT", lp, teacher, edit, 200, nil)
	call(a, "PUT", lp, teacher, edit, 409, nil)
	visible, _ = call(b, "GET", cp, student, nil, 200, nil)
	if !bytes.Contains(visible, []byte("结果说明")) {
		t.Fatal("published tutorial missing")
	}

	data, _ := call(b, "GET", cp, student, nil, 200, nil)
	if !bytes.Contains(data, []byte("两数之和")) || bytes.Contains(data, []byte(".out")) {
		t.Fatal("unexpected assignment material")
	}
	data, _ = call(a, "POST", "/exercises/"+exercise+"/submissions", student, map[string]string{"language": "python3", "source_code": "print(int(input()) + int(input()))"}, 201, nil)
	var submission struct {
		ID  json.Number `json:"submission_id"`
		Run int64       `json:"run_id"`
	}
	if err = json.Unmarshal(data, &submission); err != nil {
		t.Fatal(err)
	}
	path := "/submissions/" + submission.ID.String()
	call(b, "GET", path, other, nil, 404, nil)
	call(a, "GET", path, teacher, nil, 200, nil)
	call(b, "GET", path, student, nil, 200, nil)

	if filename := os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE"); filename != "" {
		key, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		root, err := fs.Sub(demo.Content, "testcases")
		if err != nil {
			t.Fatal(err)
		}
		transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", dir+"/judge.sock")
		}}
		defer transport.CloseIdleConnections()
		worker := judge.Worker{DB: db, Cache: cache, Cases: storage.FileStore{Source: root, CacheDir: t.TempDir()}, Node: "sandbox-test", Sandbox: judge.Sandbox{URL: "http://localhost/run", Client: &http.Client{Transport: transport}, Token: strings.TrimSpace(string(key))}}
		sent, err := teaching.DispatchOne(ctx, db, cache)
		if !sent || err != nil {
			t.Fatal("dispatch failed", err)
		}
		run, ok, err := teaching.NextRun(ctx, cache)
		if !ok || err != nil || run != submission.Run {
			t.Fatal("bad queued run", err)
		}
		if err = worker.Grade(ctx, run); err != nil {
			t.Fatal(err)
		}
		data, _ = call(b, "GET", path, student, nil, 200, nil)
		var result struct {
			Status string
			Score  float64
			Cases  []teaching.CaseResult
		}
		if err = json.Unmarshal(data, &result); err != nil || result.Status != "AC" || result.Score != 100 || len(result.Cases) != 4 {
			t.Fatalf("unexpected sandbox grade: %s", data)
		}
		grades, _ := call(a, "GET", cp+"/gradebook", teacher, nil, 200, nil)
		var entries []struct{ Score float64 }
		if err = json.Unmarshal(grades, &entries); err != nil || len(entries) != 1 || entries[0].Score != 100 {
			t.Fatal("teacher gradebook", string(grades))
		}
		grades, _ = call(b, "GET", cp+"/gradebook", other, nil, 200, nil)
		if string(grades) != "[]" {
			t.Fatal("other student could read gradebook")
		}
	}
	verifyTestcaseAccess(t, a, b, teacher, student, cp, exercise, path, os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE") != "")
	templates := "/exercises/" + exercise + "/templates"
	update := map[string]any{"template_version": 1, "languages": []string{"python3", "c"}, "starter_codes": map[string]string{"c": "/* 教学模板 */"}}
	call(a, "PUT", templates, student, update, 403, nil)
	call(a, "PUT", templates, teacher, update, 200, nil)
	call(b, "PUT", templates, teacher, update, 409, nil)
	detail, _ := call(b, "GET", cp, student, nil, 200, nil)
	if !bytes.Contains(detail, []byte("教学模板")) {
		t.Fatal("template not visible")
	}
	call(a, "POST", "/exercises/"+exercise+"/submissions", other, map[string]any{"language": "cpp", "source_code": "int main(){}"}, 403, nil)
	call(b, "POST", "/exercises/"+exercise+"/submissions", other, map[string]any{"language": "c", "template_version": 1, "source_code": "int main(){}"}, 409, nil)
	choiceLesson, err := lesson.ID.Int64()
	if err != nil {
		t.Fatal(err)
	}
	verifyChoices(t, call, a, b, cp, teacher, student, other, choiceLesson)
	call(b, "POST", "/auth/refresh", "", nil, 200, session)
	call(a, "POST", "/auth/logout", "", nil, 200, session)
	call(b, "GET", "/me", student, nil, 401, nil)
	call(b, "POST", "/auth/refresh", "", nil, 401, session)
	call(a, "POST", "/me/password", other, map[string]string{"current_password": "wrong", "new_password": newPass}, 403, nil)
	call(b, "POST", "/me/password", other, map[string]string{"current_password": password, "new_password": newPass}, 200, nil)
	call(a, "GET", "/me", other, nil, 401, nil)
	call(b, "POST", "/auth/refresh", "", nil, 401, otherSession)
	call(a, "POST", "/auth/login", "", map[string]string{"login": "other", "password": newPass}, 200, nil)

	// Reset on one node must invalidate the other node's JWT and refresh cookie.
	remote = "192.0.2.2:43210"
	operator, _ := loginAdmin(newPass, 200)
	target, targetCookie := signup("reset_target")
	var targetID, adminID string
	if err := db.QueryRow("select id::text from users where username='reset_target'").Scan(&targetID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("select id::text from users where username='eduoj_admin'").Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	path = "/admin/users/" + targetID + "/reset-password"
	resetBody := map[string]any{"current_password": newPass, "password_version": 1}
	call(b, "POST", path, teacher, resetBody, 403, nil)
	call(a, "POST", path, operator, map[string]any{"current_password": "invalid", "password_version": 1}, 403, nil)
	call(a, "POST", "/admin/users/"+adminID+"/reset-password", operator, resetBody, 409, nil)
	result, _ := call(b, "POST", path, operator, resetBody, 200, nil)
	var receipt struct {
		Secret string `json:"temporary_password"`
	}
	if json.Unmarshal(result, &receipt) != nil || len(receipt.Secret) != 32 {
		t.Fatal("missing temporary password")
	}
	call(a, "GET", "/me", target, nil, 401, nil)
	call(a, "POST", "/auth/refresh", "", nil, 401, targetCookie)
	call(a, "POST", path, operator, resetBody, 409, nil)
	call(b, "POST", path, operator, resetBody, 429, nil)
	call(a, "POST", "/auth/login", "", map[string]string{"login": "reset_target", "password": password}, 401, nil)
	signed, cookies := call(a, "POST", "/auth/login", "", map[string]string{"login": "reset_target", "password": receipt.Secret}, 200, nil)
	var temporary struct {
		Token string `json:"access_token"`
	}
	if json.Unmarshal(signed, &temporary) != nil {
		t.Fatal("bad session")
	}
	me, _ := call(b, "GET", "/me", temporary.Token, nil, 200, nil)
	if !bytes.Contains(me, []byte(`"must_change_password":true`)) {
		t.Fatal("missing password gate")
	}
	call(a, "GET", "/courses", temporary.Token, nil, 403, nil)
	call(b, "PATCH", "/me", temporary.Token, map[string]string{"display_name": "blocked"}, 403, nil)
	call(b, "POST", "/me/password", temporary.Token, map[string]string{"current_password": receipt.Secret, "new_password": newPass}, 200, nil)
	call(a, "POST", "/auth/refresh", "", nil, 401, cookies[0])
	call(b, "POST", "/auth/login", "", map[string]string{"login": "reset_target", "password": newPass}, 200, nil)
	var logged bool
	if err := db.QueryRow("SELECT ended_at IS NOT NULL FROM account_password_resets WHERE actor_id=$1 AND user_id=$2", adminID, targetID).Scan(&logged); err != nil || !logged {
		t.Fatal("reset audit")
	}
	secret, err := accounts.RecoverAdmin(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	call(a, "GET", "/me", operator, nil, 401, nil)
	restricted, _ := loginAdmin(secret, 200)
	call(a, "GET", "/admin/users", restricted, nil, 403, nil)
	if _, err = db.Exec("UPDATE account_password_resets SET expires_at=now()-interval '1 second' WHERE actor_id IS NULL"); err != nil {
		t.Fatal(err)
	}
	call(b, "GET", "/me", restricted, nil, 401, nil)
	loginAdmin(secret, 401)
}
