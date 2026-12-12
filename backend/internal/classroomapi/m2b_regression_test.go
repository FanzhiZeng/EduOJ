package classroomapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestM2bSecurityAndConcurrencyRegressions(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_m2b_qa?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 4})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	app := classroomapi.Server{
		DB:            db,
		Cache:         cache,
		SigningKey:    bytes.Repeat([]byte("q"), 32),
		Files:         storage.Courseware{Directory: t.TempDir()},
		FileServeMode: "direct",
	}
	h := app.Handler()
	const pass = "qa-regression-password-123"

	var ipSeq atomic.Int64
	raw := func(method, path, token, mime string, body io.Reader, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://classroom.test/api/v1"+path, body)
		n := ipSeq.Add(1)
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1234", (n%250)+1)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mime != "" {
			req.Header.Set("Content-Type", mime)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	call := func(method, path, token string, body any, want int) (json.RawMessage, []*http.Cookie) {
		t.Helper()
		var reader io.Reader
		mime := ""
		if body != nil {
			input, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(input)
			mime = "application/json"
		}
		w := raw(method, path, token, mime, reader, nil)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var result struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatalf("%s %s: invalid json %q: %v", method, path, w.Body.String(), err)
		}
		return result.Data, w.Result().Cookies()
	}

	mustID := func(b json.RawMessage) string {
		t.Helper()
		var data struct{ ID int64 }
		if err := json.Unmarshal(b, &data); err != nil || data.ID == 0 {
			t.Fatalf("expected non-zero id, got %s", b)
		}
		return fmt.Sprint(data.ID)
	}

	// 1. Reserved admin identity cannot be claimed via public registration.
	call("POST", "/auth/register", "", map[string]string{
		"username": accounts.AdminName,
		"email":    "someone@example.invalid",
		"password": pass,
	}, 409)
	call("POST", "/auth/register", "", map[string]string{
		"username": "qa_impostor",
		"email":    accounts.AdminEmail,
		"password": pass,
	}, 409)

	// Seed an isolated secondary admin so this test never touches eduoj_admin.
	adminHash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
		VALUES ('qa_admin','qa_admin@example.invalid','QA Admin',$1,'admin') ON CONFLICT(username) DO NOTHING`, string(adminHash)); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	ids := map[string]string{}
	cookies := map[string]*http.Cookie{}
	for _, name := range []string{"qa_admin", "qa_t1", "qa_t2", "qa_ta", "qa_stu", "qa_out"} {
		if name != "qa_admin" {
			data, _ := call("POST", "/auth/register", "", map[string]string{
				"username": name,
				"email":    name + "@example.invalid",
				"password": pass,
			}, 201)
			ids[name] = mustID(data)
		}
		data, ck := call("POST", "/auth/login", "", map[string]string{"login": name, "password": pass}, 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[name] = login.Token
		if len(ck) > 0 {
			cookies[name] = ck[0]
		}
	}

	// 2. Admin password change validation & immediate multi-session revocation.
	admin2Data, admin2Cookies := call("POST", "/auth/login", "", map[string]string{"login": "qa_admin", "password": pass}, 200)
	var admin2Login struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(admin2Data, &admin2Login); err != nil {
		t.Fatal(err)
	}
	call("POST", "/admin/password", tokens["qa_admin"], map[string]string{"current_password": pass, "new_password": "short"}, 400)
	call("POST", "/admin/password", tokens["qa_admin"], map[string]string{"current_password": pass, "new_password": pass}, 400)
	call("POST", "/admin/password", tokens["qa_t1"], map[string]string{"current_password": pass, "new_password": "another-strong-password"}, 403)
	const rotatedPass = "qa-admin-rotated-password-456"
	call("POST", "/admin/password", tokens["qa_admin"], map[string]string{"current_password": pass, "new_password": rotatedPass}, 200)
	// Both existing access tokens and refresh cookies must be revoked immediately.
	call("GET", "/me", tokens["qa_admin"], nil, 401)
	call("GET", "/me", admin2Login.Token, nil, 401)
	if w := raw("POST", "/auth/refresh", "", "", nil, cookies["qa_admin"]); w.Code != 401 {
		t.Fatalf("revoked admin refresh cookie #1: got %d want 401", w.Code)
	}
	if w := raw("POST", "/auth/refresh", "", "", nil, admin2Cookies[0]); w.Code != 401 {
		t.Fatalf("revoked admin refresh cookie #2: got %d want 401", w.Code)
	}
	newAdminData, _ := call("POST", "/auth/login", "", map[string]string{"login": "qa_admin", "password": rotatedPass}, 200)
	var newAdminLogin struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(newAdminData, &newAdminLogin); err != nil {
		t.Fatal(err)
	}
	admin := newAdminLogin.Token

	// 3. Setup two courses owned by qa_t1 to verify cross-course isolation & TA boundaries.
	cAData, _ := call("POST", "/courses", admin, map[string]string{"slug": "qa-course-a", "title": "QA 课程 A", "teacher": "qa_t1"}, 201)
	cBData, _ := call("POST", "/courses", admin, map[string]string{"slug": "qa-course-b", "title": "QA 课程 B", "teacher": "qa_t1"}, 201)
	courseA, courseB := mustID(cAData), mustID(cBData)
	baseA, baseB := "/courses/"+courseA, "/courses/"+courseB

	call("PUT", baseA+"/members", tokens["qa_t1"], map[string]string{"login": "qa_ta", "role": "ta"}, 200)
	// TAs can edit settings in their course, but cannot publish it or manage its roster.
	ta := tokens["qa_ta"]
	settings := map[string]any{"title": "QA 课程 A", "visibility": "public", "enrollment_mode": "invite", "revision": 1}
	call("PATCH", baseA+"/learning-access", ta, map[string]any{"learning_open": true, "revision": 1}, 403)
	call("PATCH", baseA, ta, settings, 200)
	detail, _ := call("GET", baseA, ta, nil, 200)
	if !bytes.Contains(detail, []byte(`"join_code":"`)) {
		t.Fatal("missing TA invite code")
	}
	settings["enrollment_mode"] = "self"
	settings["revision"] = 2
	call("PATCH", baseA, ta, settings, 200)
	call("GET", baseA+"/members", ta, nil, 200)
	call("PUT", baseA+"/members", ta, map[string]string{"login": "qa_ta", "role": "teacher"}, 403)
	call("DELETE", baseA+"/members/"+ids["qa_t1"], ta, nil, 403)
	call("POST", baseA+"/archive", ta, map[string]int{"revision": 1}, 403)
	call("DELETE", baseA, ta, nil, 403)
	call("PATCH", baseB+"/learning-access", ta, map[string]any{"learning_open": true, "revision": 1}, 403)
	call("PATCH", baseB, ta, settings, 403)
	call("POST", baseB+"/archive", ta, map[string]int{"revision": 1}, 403)
	call("DELETE", baseB, ta, nil, 403)
	call("GET", "/admin/users", ta, nil, 403)

	call("PATCH", baseA+"/learning-access", tokens["qa_t1"], map[string]any{"learning_open": true, "revision": 3}, 200)
	call("PATCH", baseB+"/learning-access", tokens["qa_t1"], map[string]any{"learning_open": true, "revision": 1}, 200)
	call("POST", baseA+"/join", tokens["qa_stu"], nil, 200)

	// 4. Cross-course chapter and asset IDOR checks.
	chAData, _ := call("POST", baseA+"/chapters", tokens["qa_ta"], map[string]any{"title": "A 章节", "sort_order": 1, "is_visible": true}, 200)
	var chA struct{ ID int64 }
	_ = json.Unmarshal(chAData, &chA)
	// Updating Course A's chapter through Course B's endpoint must fail with 404.
	call("PUT", baseB+"/chapters/"+fmt.Sprint(chA.ID), tokens["qa_t1"], map[string]any{"title": "跨课篡改", "sort_order": 2}, 404)
	// Attaching Course A's chapter to a Course B lesson must fail with 400.
	call("POST", baseB+"/lessons", tokens["qa_t1"], map[string]any{
		"title":        "跨课章节",
		"content_type": "markdown",
		"content_md":   "# hi",
		"chapter_id":   chA.ID,
		"is_visible":   true,
	}, 400)

	pdf := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	up := raw("POST", baseA+"/assets?name="+url.QueryEscape("lecture.pdf"), tokens["qa_ta"], "application/pdf", bytes.NewReader(pdf), nil)
	if up.Code != 201 {
		t.Fatalf("upload pdf: got %d %s", up.Code, up.Body.String())
	}
	var upResp struct {
		Data struct {
			ID int64 `json:"id"`
		}
	}
	_ = json.Unmarshal(up.Body.Bytes(), &upResp)
	assetID := upResp.Data.ID

	// Attaching PDF asset with wrong content_type in the same course must fail with 400.
	call("POST", baseA+"/lessons", tokens["qa_ta"], map[string]any{
		"title":        "错类型课件",
		"content_type": "docx",
		"asset_id":     assetID,
		"is_visible":   true,
	}, 400)
	// Attaching Course A's asset to Course B must fail with 400.
	call("POST", baseB+"/lessons", tokens["qa_t1"], map[string]any{
		"title":        "跨课课件",
		"content_type": "slide_pdf",
		"asset_id":     assetID,
		"is_visible":   true,
	}, 400)

	// 5. Immediate authorization revocation on unpublish & public->private switch.
	lData, _ := call("POST", baseA+"/lessons", tokens["qa_ta"], map[string]any{
		"title":        "公开试看讲义",
		"content_type": "slide_pdf",
		"asset_id":     assetID,
		"chapter_id":   chA.ID,
		"is_visible":   true, "asset_visible": true,
		"is_free_preview": true,
	}, 201)
	lessonID := mustID(lData)
	assetURL := fmt.Sprintf("/lessons/%s/asset?asset_id=%d", lessonID, assetID)

	assertAsset := func(token string, want int) {
		t.Helper()
		w := raw("GET", assetURL, token, "", nil, nil)
		if w.Code != want {
			t.Fatalf("GET %s: got %d want %d (%s)", assetURL, w.Code, want, w.Body.String())
		}
		if want == 200 {
			if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
				t.Fatalf("expected no-store Cache-Control, got %q", w.Header().Get("Cache-Control"))
			}
			if w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("expected nosniff header, got %q", w.Header().Get("X-Content-Type-Options"))
			}
		}
	}

	assertAsset("", 200)
	assertAsset(tokens["qa_stu"], 200)

	// Unpublishing the lesson must immediately revoke both guest and enrolled student, while TA/teacher keep access.
	call("PUT", baseA+"/lessons/"+lessonID, tokens["qa_ta"], map[string]any{
		"title":        "公开试看讲义",
		"content_type": "slide_pdf",
		"asset_id":     assetID,
		"chapter_id":   chA.ID,
		"revision":     1,
		"is_visible":   false, "asset_visible": true, "course_revision": 4,
		"is_free_preview": true,
	}, 200)
	assertAsset("", 403)
	assertAsset(tokens["qa_stu"], 403)
	assertAsset(tokens["qa_ta"], 200)

	// Republish with free preview, then flip course visibility public -> private: anonymous access must be revoked immediately!
	call("PUT", baseA+"/lessons/"+lessonID, tokens["qa_ta"], map[string]any{
		"title":        "公开试看讲义",
		"content_type": "slide_pdf",
		"asset_id":     assetID,
		"chapter_id":   chA.ID,
		"revision":     2,
		"is_visible":   true, "asset_visible": true, "course_revision": 5,
		"is_free_preview": true,
	}, 200)
	assertAsset("", 200)

	call("PATCH", baseA, tokens["qa_t1"], map[string]any{
		"title":           "QA 课程 A",
		"visibility":      "private",
		"enrollment_mode": "manual", "revision": 6,
	}, 200)
	assertAsset("", 403)
	assertAsset(tokens["qa_out"], 403)
	assertAsset(tokens["qa_stu"], 200)

	// 6. Concurrent deactivation of teacher 1 vs removal of teacher 2 must preserve >=1 active teacher.
	call("PUT", baseA+"/members", tokens["qa_t1"], map[string]string{"login": "qa_t2", "role": "teacher"}, 200)
	// First soft-delete course B so qa_t1 is only sole-teacher candidate on course A.
	call("POST", baseB+"/archive", admin, map[string]int{"revision": 2}, 200)
	call("GET", baseB+"/members", admin, nil, 200)
	call("GET", baseB+"/members", tokens["qa_out"], nil, 403)
	call("PUT", baseB+"/members", admin, map[string]string{"login": "qa_out", "role": "student"}, 403)
	call("DELETE", baseB, admin, nil, 200)
	call("GET", baseB+"/members", admin, nil, 403)

	codes := make(chan int, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		body, _ := json.Marshal(map[string]bool{"is_active": false})
		codes <- raw("PATCH", "/admin/users/"+ids["qa_t1"], admin, "application/json", bytes.NewReader(body), nil).Code
	}()
	go func() {
		defer wg.Done()
		codes <- raw("DELETE", baseA+"/members/"+ids["qa_t2"], admin, "", nil, nil).Code
	}()
	wg.Wait()
	close(codes)
	seen := map[int]int{}
	for c := range codes {
		seen[c]++
	}
	if seen[200] != 1 || seen[409] != 1 {
		t.Fatalf("concurrent deactivate vs remove last teacher race: got %v, want one 200 and one 409", seen)
	}

	// Batch 2: exercise the entire lifetime without publishing any content in bulk.
	created, _ := call("POST", "/courses", admin, map[string]string{"slug": "course-state", "title": "状态测试", "teacher": "qa_out"}, 201)
	key := mustID(created)
	base := "/courses/" + key
	get := func(token string) string {
		data, _ := call("GET", base, token, nil, 200)
		return string(data)
	}
	require := func(data string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(data, part) {
				t.Fatalf("missing %s from %s", part, data)
			}
		}
	}
	require(get(admin), `"visibility":"private"`, `"learning_open":false`, `"enrollment_mode":"manual"`, `"join_code":null`)
	call("GET", base, "", nil, 404)
	call("POST", base+"/join", tokens["qa_stu"], nil, 403)
	call("PUT", base+"/members", admin, map[string]string{"login": "qa_ta", "role": "ta"}, 200)
	call("POST", base+"/students", ta, map[string]string{"login": "qa_stu", "role": "teacher"}, 400)
	call("POST", base+"/students", tokens["qa_stu"], map[string]string{"login": "qa_stu"}, 403)
	call("POST", base+"/students", ta, map[string]string{"login": "qa_stu"}, 201)
	call("POST", base+"/students", ta, map[string]string{"login": "qa_out"}, 200)
	require(get(tokens["qa_out"]), `"role":"teacher"`)
	call("POST", base+"/students", ta, map[string]string{"login": "qa_stu"}, 200)
	call("POST", base+"/students", tokens["qa_stu"], map[string]string{"login": "qa_t2"}, 403)
	call("GET", base+"/members", ta, nil, 200)
	call("POST", base+"/chapters", ta, map[string]any{"title": "hidden chapter"}, 200)
	for _, v := range []bool{false, true} {
		call("POST", base+"/lessons", ta, map[string]any{"title": fmt.Sprintf("lesson-%t", v), "content_type": "markdown", "content_md": "preview-body", "is_visible": v, "asset_visible": true, "is_free_preview": true}, 201)
	}
	config := map[string]any{"title": "状态测试", "visibility": "private", "enrollment_mode": "self", "revision": 1}
	call("PATCH", base, ta, config, 400)
	config["visibility"] = "public"
	call("PATCH", base, ta, config, 200)
	call("PATCH", base, ta, config, 409)
	require(get(""), `"lessons":[]`, `"chapters":[]`)
	require(get(tokens["qa_stu"]), `"lessons":[]`, `"role":"student"`)
	call("POST", base+"/join", ta, nil, 200)
	require(get(ta), `"role":"ta"`)
	call("POST", base+"/publish", admin, nil, 410)
	access := map[string]any{"learning_open": true, "revision": 2}
	call("PATCH", base+"/learning-access", ta, access, 403)
	call("PATCH", base+"/learning-access", tokens["qa_out"], access, 200)
	call("PATCH", base+"/learning-access", admin, access, 409)
	opened := get(tokens["qa_stu"])
	require(opened, "lesson-true", "preview-body")
	if strings.Contains(opened, "lesson-false") {
		t.Fatal("opening course exposed hidden lesson")
	}
	require(get(""), "preview-body")
	access["learning_open"] = false
	access["revision"] = 3
	call("PATCH", base+"/learning-access", admin, access, 200)
	require(get(""), `"lessons":[]`)
	call("GET", base+"/gradebook/matrix", tokens["qa_stu"], nil, 200)
	access["learning_open"] = true
	access["revision"] = 4
	call("PATCH", base+"/learning-access", admin, access, 200)
	config["enrollment_mode"] = "invite"
	config["revision"] = 5
	data, _ := call("PATCH", base, ta, config, 200)
	var join struct {
		Code string `json:"join_code"`
	}
	if json.Unmarshal(data, &join) != nil || len(join.Code) != 8 || strings.Contains(get(""), join.Code) {
		t.Fatal("bad invite visibility")
	}
	call("POST", base+"/archive", admin, map[string]int{"revision": 6}, 200)
	call("GET", base, "", nil, 404)
	require(get(tokens["qa_stu"]), "lesson-true", `"enrollment_mode":"manual"`)
	call("GET", base+"/members", ta, nil, 200)
	call("POST", base+"/students", ta, map[string]string{"login": "qa_t2"}, 403)
	call("POST", base+"/restore", ta, map[string]int{"revision": 7}, 403)
	account := "/admin/users/" + ids["qa_out"]
	call("PATCH", account, admin, map[string]bool{"is_active": false}, 200)
	call("POST", base+"/restore", admin, map[string]int{"revision": 7}, 409)
	call("PATCH", account, admin, map[string]bool{"is_active": true}, 200)
	call("POST", base+"/restore", admin, map[string]int{"revision": 7}, 200)
	require(get(admin), `"learning_open":true`, `"enrollment_mode":"manual"`, `"join_code":null`)
	call("POST", "/courses/join-by-code", tokens["qa_stu"], map[string]string{"code": join.Code}, 403)
	call("POST", base+"/join", tokens["qa_stu"], nil, 403)
	var auditOK bool
	if err := db.QueryRowContext(ctx, `SELECT count(*)=7 AND NOT bool_or(meta_json::text LIKE '%'||$2||'%') FROM audit_logs
 WHERE course_id=$1 AND action IN ('course.settings','course.learning_access','course.archive','course.restore')`, key, join.Code).Scan(&auditOK); err != nil || !auditOK {
		t.Fatal("missing or unredacted audit", err)
	}
}
