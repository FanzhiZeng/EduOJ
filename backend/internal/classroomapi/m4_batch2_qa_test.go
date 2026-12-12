package classroomapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestBatch2CourseLifecycleRosterAndAuditQA(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	ctx := context.Background()

	db, err := sql.Open("pgx", "postgresql:///eduoj_batch2_qa?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 10})
	defer cache.Close()
	if err := teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	app := classroomapi.Server{
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("b"), 32),
	}
	h := app.Handler()

	const pass = "qa-batch2-password-123"
	var ipSeq atomic.Int64
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		var reader io.Reader
		mime := ""
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(encoded)
			mime = "application/json"
		}
		req := httptest.NewRequest(method, "https://classroom.test/api/v1"+path, reader)
		req.RemoteAddr = fmt.Sprintf("198.51.101.%d:44321", (ipSeq.Add(1)%250)+1)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mime != "" {
			req.Header.Set("Content-Type", mime)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var res struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s %s invalid json: %v", method, path, err)
		}
		return res.Data
	}
	mustID := func(b json.RawMessage) int64 {
		t.Helper()
		var v struct{ ID int64 }
		if err := json.Unmarshal(b, &v); err != nil || v.ID == 0 {
			t.Fatalf("expected non-zero id, got %s", b)
		}
		return v.ID
	}

	adminHash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
		VALUES ('b2_admin','b2_admin@qa.invalid','B2 Admin',$1,'admin') ON CONFLICT(username) DO NOTHING`, string(adminHash)); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	ids := map[string]int64{}
	for _, name := range []string{"b2_admin", "b2_t1", "b2_t2", "b2_ta", "b2_stu1", "b2_stu2", "b2_inactive"} {
		if name != "b2_admin" {
			ids[name] = mustID(call("POST", "/auth/register", "", map[string]string{
				"username": name, "email": name + "@qa.invalid", "password": pass,
			}, 201))
		}
		data := call("POST", "/auth/login", "", map[string]string{"login": name, "password": pass}, 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[name] = login.Token
	}

	// Deactivate b2_inactive before testing account guards.
	call("PATCH", fmt.Sprintf("/admin/users/%d", ids["b2_inactive"]), tokens["b2_admin"], map[string]bool{"is_active": false}, 200)

	// Admin cannot assign a deactivated user as initial teacher.
	call("POST", "/courses", tokens["b2_admin"], map[string]string{
		"slug": "b2-bad-teacher", "title": "Bad", "teacher": "b2_inactive",
	}, 404)

	// Create Course A (owner b2_t1), Course B (owner b2_t2), and Course C (never opened before archive).
	courseA := mustID(call("POST", "/courses", tokens["b2_admin"], map[string]string{
		"slug": "b2-course-a", "title": "课程 A", "teacher": "b2_t1",
	}, 201))
	courseB := mustID(call("POST", "/courses", tokens["b2_admin"], map[string]string{
		"slug": "b2-course-b", "title": "课程 B", "teacher": "b2_t2",
	}, 201))
	courseC := mustID(call("POST", "/courses", tokens["b2_admin"], map[string]string{
		"slug": "b2-course-c", "title": "未开课即归档", "teacher": "b2_t1",
	}, 201))
	baseA, baseB, baseC := fmt.Sprintf("/courses/%d", courseA), fmt.Sprintf("/courses/%d", courseB), fmt.Sprintf("/courses/%d", courseC)

	// b2_ta is TA in Course A and student in Course B.
	call("PUT", baseA+"/members", tokens["b2_t1"], map[string]string{"login": "b2_ta", "role": "ta"}, 200)
	call("POST", baseB+"/students", tokens["b2_t2"], map[string]string{"login": "b2_ta"}, 201)

	// 1. Cross-course isolation: TA of Course A has ZERO staff privilege in Course B (where b2_ta is student).
	call("GET", baseB+"/members", tokens["b2_ta"], nil, 403)
	call("POST", baseB+"/students", tokens["b2_ta"], map[string]string{"login": "b2_stu1"}, 403)
	call("PATCH", baseB, tokens["b2_ta"], map[string]any{
		"title": "越权改名", "visibility": "public", "enrollment_mode": "self", "revision": 1,
	}, 403)
	call("PATCH", baseB+"/learning-access", tokens["b2_ta"], map[string]any{"learning_open": true, "revision": 1}, 403)
	call("POST", baseB+"/archive", tokens["b2_ta"], map[string]int{"revision": 1}, 403)
	call("POST", baseB+"/restore", tokens["b2_ta"], map[string]int{"revision": 1}, 403)
	call("DELETE", baseB, tokens["b2_ta"], nil, 403)

	// 2. TA add-student-only semantics & deactivated user rejection in Course A.
	call("POST", baseA+"/students", tokens["b2_ta"], map[string]string{"login": "b2_inactive"}, 404)
	call("PUT", baseA+"/members", tokens["b2_t1"], map[string]string{"login": "b2_inactive", "role": "student"}, 404)
	call("POST", baseA+"/students", tokens["b2_ta"], map[string]string{"login": "  "}, 404)
	call("POST", baseA+"/students", tokens["b2_ta"], map[string]string{"login": "b2_stu1", "role": "ta"}, 400)

	// Add by case-insensitive email -> 201 {"added":true}.
	addResp := call("POST", baseA+"/students", tokens["b2_ta"], map[string]string{"login": "B2_STU1@QA.INVALID"}, 201)
	if !bytes.Contains(addResp, []byte(`"added":true`)) {
		t.Fatalf("expected added:true, got %s", addResp)
	}
	// Re-adding existing teacher returns 200 {"added":false} and keeps teacher role without extra audit row.
	var auditBefore int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_logs WHERE course_id=$1 AND action='member.change'", courseA).Scan(&auditBefore); err != nil {
		t.Fatal(err)
	}
	dupResp := call("POST", baseA+"/students", tokens["b2_ta"], map[string]string{"login": "b2_t1"}, 200)
	if !bytes.Contains(dupResp, []byte(`"added":false`)) {
		t.Fatalf("expected added:false on existing teacher, got %s", dupResp)
	}
	call("PUT", baseA+"/members", tokens["b2_t1"], map[string]string{"login": "b2_ta", "role": "ta"}, 200)
	var auditAfter int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_logs WHERE course_id=$1 AND action='member.change'", courseA).Scan(&auditAfter); err != nil {
		t.Fatal(err)
	}
	if auditAfter != auditBefore {
		t.Fatalf("no-op duplicate POST /students should not add audit rows: before=%d after=%d", auditBefore, auditAfter)
	}
	if !bytes.Contains(call("GET", baseA, tokens["b2_t1"], nil, 200), []byte(`"role":"teacher"`)) {
		t.Fatal("teacher role overwritten by TA POST /students")
	}

	// 3. Settings validation, invite rotation, and old code invalidation.
	call("PATCH", baseA, tokens["b2_ta"], map[string]any{
		"title": "课程 A", "visibility": "private", "enrollment_mode": "manual", "rotate_code": true, "revision": 1,
	}, 400)
	call("PATCH", baseA, tokens["b2_ta"], map[string]any{
		"title": "课程 A", "visibility": "private", "enrollment_mode": "self", "revision": 1,
	}, 400)
	call("PATCH", baseA, tokens["b2_ta"], map[string]any{
		"title": "课程 A", "visibility": "public", "enrollment_mode": "invite", "revision": 0,
	}, 400)

	var code1 struct {
		Code     string `json:"join_code"`
		Revision int64  `json:"revision"`
	}
	if err := json.Unmarshal(call("PATCH", baseA, tokens["b2_ta"], map[string]any{
		"title": "课程 A", "visibility": "private", "enrollment_mode": "invite", "revision": 1,
	}, 200), &code1); err != nil || len(code1.Code) != 8 || code1.Revision != 2 {
		t.Fatalf("unexpected first invite code: %+v err=%v", code1, err)
	}
	// Rotate code -> old code immediately 403, new code admits b2_stu2 (even while learning_open=false!).
	var code2 struct {
		Code     string `json:"join_code"`
		Revision int64  `json:"revision"`
	}
	if err := json.Unmarshal(call("PATCH", baseA, tokens["b2_ta"], map[string]any{
		"title": "课程 A", "visibility": "private", "enrollment_mode": "invite", "rotate_code": true, "revision": 2,
	}, 200), &code2); err != nil || len(code2.Code) != 8 || code2.Code == code1.Code || code2.Revision != 3 {
		t.Fatalf("unexpected rotated code: %+v err=%v", code2, err)
	}
	call("POST", "/courses/join-by-code", tokens["b2_stu2"], map[string]string{"code": code1.Code}, 403)
	call("POST", "/courses/join-by-code", tokens["b2_inactive"], map[string]string{"code": code2.Code}, 401)
	call("POST", "/courses/join-by-code", tokens["b2_stu2"], map[string]string{"code": code2.Code}, 200)

	// 4. Restore on non-archived course returns 409; double-archive returns 403.
	call("POST", baseA+"/restore", tokens["b2_t1"], map[string]int{"revision": 3}, 409)
	call("PATCH", baseA+"/learning-access", tokens["b2_t1"], map[string]any{"learning_open": true, "revision": 3}, 200)
	lessonA := mustID(call("POST", baseA+"/lessons", tokens["b2_ta"], map[string]any{
		"title": "可见课时", "content_type": "markdown", "content_md": "# 复习资料", "is_visible": true, "asset_visible": true,
	}, 201))
	choiceA := mustID(call("POST", baseA+"/exercises", tokens["b2_ta"], map[string]any{
		"type": "single_choice", "title": "单选", "prompt_md": "选 A", "options": []string{"A", "B"},
		"correct": []int{0}, "explanation_md": "", "partial_credit": false, "max_score": 10, "lesson_id": lessonA, "is_visible": true,
	}, 201))
	// The admin-exclusion assertion below uses a graded assignment.
	if _, err := db.Exec("UPDATE exercises SET purpose='graded' WHERE id=$1", choiceA); err != nil {
		t.Fatal(err)
	}
	// Student submits before archive, then course is archived -> read-only review works, new submission rejected.
	call("POST", fmt.Sprintf("/exercises/%d/submissions", choiceA), tokens["b2_stu1"], map[string]any{"answer": []int{0}, "revision": 1}, 201)
	call("POST", baseA+"/archive", tokens["b2_t1"], map[string]int{"revision": 4}, 200)
	call("POST", baseA+"/archive", tokens["b2_t1"], map[string]int{"revision": 5}, 403)

	archivedView := call("GET", baseA, tokens["b2_stu1"], nil, 200)
	if !bytes.Contains(archivedView, []byte("复习资料")) {
		t.Fatalf("archived enrolled student lost review content: %s", archivedView)
	}
	call("GET", baseA+"/gradebook/matrix", tokens["b2_stu1"], nil, 200)
	call("POST", fmt.Sprintf("/exercises/%d/submissions", choiceA), tokens["b2_stu1"], map[string]any{"answer": []int{0}, "revision": 1}, 403)
	call("POST", "/courses/join-by-code", tokens["b2_t2"], map[string]string{"code": code2.Code}, 403)

	// Restore Course A -> learning_open stays true, enrollment_mode=manual, old code2 still 403.
	call("POST", baseA+"/restore", tokens["b2_t1"], map[string]int{"revision": 5}, 200)
	restoredView := call("GET", baseA, tokens["b2_t1"], nil, 200)
	if !bytes.Contains(restoredView, []byte(`"learning_open":true`)) || !bytes.Contains(restoredView, []byte(`"enrollment_mode":"manual"`)) || !bytes.Contains(restoredView, []byte(`"join_code":null`)) {
		t.Fatalf("unexpected restored course state: %s", restoredView)
	}
	call("POST", "/courses/join-by-code", tokens["b2_t2"], map[string]string{"code": code2.Code}, 403)

	// 5. Course C archived BEFORE ever opening: enrolled student sees empty lessons/exercises, still gets gradebook 200.
	call("POST", baseC+"/students", tokens["b2_t1"], map[string]string{"login": "b2_stu1"}, 201)
	call("POST", baseC+"/lessons", tokens["b2_t1"], map[string]any{
		"title": "未开课课件", "content_type": "markdown", "content_md": "secret-before-open", "is_visible": true, "asset_visible": true,
	}, 201)
	call("POST", baseC+"/archive", tokens["b2_t1"], map[string]int{"revision": 1}, 200)
	cView := call("GET", baseC, tokens["b2_stu1"], nil, 200)
	if bytes.Contains(cView, []byte("secret-before-open")) || !bytes.Contains(cView, []byte(`"lessons":[]`)) {
		t.Fatalf("unopened archived course leaked lesson to student: %s", cView)
	}
	call("GET", baseC+"/gradebook/matrix", tokens["b2_stu1"], nil, 200)

	// 6. Soft-delete Course C -> all regular endpoints & restore denied.
	call("DELETE", baseC, tokens["b2_t1"], nil, 200)
	call("GET", baseC, tokens["b2_t1"], nil, 404)
	call("GET", baseC+"/members", tokens["b2_t1"], nil, 403)
	call("POST", baseC+"/restore", tokens["b2_admin"], map[string]int{"revision": 3}, 403)
	call("POST", baseC+"/students", tokens["b2_admin"], map[string]string{"login": "b2_stu2"}, 403)
	call("GET", baseC+"/gradebook/matrix", tokens["b2_stu1"], nil, 404)

	// A03 allows joining. Even a legacy administrator membership must never skew reports.
	call("POST", baseA+"/students", tokens["b2_ta"], map[string]string{"login": "b2_admin"}, 403)
	call("PUT", baseA+"/members", tokens["b2_t1"], map[string]string{"login": "b2_admin", "role": "student"}, 403)
	if _, err := db.ExecContext(ctx, "INSERT INTO course_members SELECT $1,id,'student' FROM users WHERE username='b2_admin'", courseA); err != nil {
		t.Fatal(err)
	}
	matrix := call("GET", baseA+"/gradebook/matrix", tokens["b2_ta"], nil, 200)
	if bytes.Contains(matrix, []byte("b2_admin")) || !bytes.Contains(matrix, []byte(`"average":5`)) {
		t.Fatalf("admin affected class summary: %s", matrix)
	}
	// 7. Audit logs must record every lifecycle/member mutation and NEVER leak any invite code plaintext.
	var leaked int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_logs WHERE meta_json::text LIKE '%'||$1||'%' OR meta_json::text LIKE '%'||$2||'%'`, code1.Code, code2.Code).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("invite code leaked into audit_logs: count=%d err=%v", leaked, err)
	}
	var actions int
	if err := db.QueryRowContext(ctx, `SELECT count(DISTINCT action) FROM audit_logs WHERE course_id IN ($1,$2)
		AND action IN ('course.create','course.settings','course.learning_access','course.archive','course.restore','course.delete','member.change')`, courseA, courseC).Scan(&actions); err != nil || actions != 7 {
		t.Fatalf("expected all 7 distinct audit actions, got %d (err=%v)", actions, err)
	}

	t.Run("ContentVisibilityAndTrialHistory", func(t *testing.T) { verifyVisibility(t, db, tokens, call) })
}
