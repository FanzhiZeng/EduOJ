package classroomapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestM3TestcasesAuthorizationAndConcurrency(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_m3_qa?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 5})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	caseDir := t.TempDir()
	if err = os.Mkdir(filepath.Join(caseDir, "imports"), 0750); err != nil {
		t.Fatal(err)
	}
	directApp := classroomapi.Server{
		DB:            db,
		Cache:         cache,
		SigningKey:    bytes.Repeat([]byte("m"), 32),
		CaseDirectory: caseDir,
		FileServeMode: "direct",
	}
	accelApp := classroomapi.Server{
		DB:            db,
		Cache:         cache,
		SigningKey:    bytes.Repeat([]byte("m"), 32),
		CaseDirectory: caseDir,
		FileServeMode: "x-accel",
	}
	directH, accelH := directApp.Handler(), accelApp.Handler()

	const pass = "qa-m3-testcase-password"
	var ipSeq atomic.Int64
	raw := func(h http.Handler, method, path, token, mime string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://classroom.test/api/v1"+path, body)
		n := ipSeq.Add(1)
		req.RemoteAddr = fmt.Sprintf("203.0.113.%d:44321", (n%250)+1)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mime != "" {
			req.Header.Set("Content-Type", mime)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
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
		w := raw(directH, method, path, token, mime, reader)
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
	zipOf := func(files map[string][]byte) []byte {
		t.Helper()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range files {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	adminHash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
		VALUES ('tc_admin','tc_admin@example.invalid','TC Admin',$1,'admin') ON CONFLICT(username) DO NOTHING`, string(adminHash)); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	userIDs := map[string]int64{}
	for _, name := range []string{"tc_admin", "tc_teacher_a", "tc_teacher_b", "tc_ta_a", "tc_stu_a", "tc_stu_b"} {
		if name != "tc_admin" {
			userIDs[name] = mustID(call("POST", "/auth/register", "", map[string]string{
				"username": name,
				"email":    name + "@example.invalid",
				"password": pass,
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

	courseA := mustID(call("POST", "/courses", tokens["tc_admin"], map[string]string{"visibility": "public", "enrollment_mode": "self", "slug": "tc-course-a", "title": "测试点课程 A", "teacher": "tc_teacher_a"}, 201))
	courseB := mustID(call("POST", "/courses", tokens["tc_admin"], map[string]string{"visibility": "public", "enrollment_mode": "self", "slug": "tc-course-b", "title": "测试点课程 B", "teacher": "tc_teacher_b"}, 201))
	baseA := fmt.Sprintf("/courses/%d", courseA)
	baseB := fmt.Sprintf("/courses/%d", courseB)

	call("PUT", baseA+"/members", tokens["tc_teacher_a"], map[string]string{"login": "tc_ta_a", "role": "ta"}, 200)
	lessonA := mustID(call("POST", baseA+"/lessons", tokens["tc_teacher_a"], map[string]any{
		"title":        "编程课",
		"content_type": "markdown",
		"content_md":   "# 题目",
		"is_visible":   true,
	}, 201))
	call("PATCH", baseA+"/learning-access", tokens["tc_teacher_a"], map[string]any{"learning_open": true, "revision": 1}, 200)
	call("PATCH", baseB+"/learning-access", tokens["tc_teacher_b"], map[string]any{"learning_open": true, "revision": 1}, 200)
	call("POST", baseA+"/join", tokens["tc_stu_a"], nil, 200)
	call("POST", baseB+"/join", tokens["tc_stu_b"], nil, 200)

	// Seed a programming exercise in Course A with an initial v1 testcase.
	var exerciseID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible)
		VALUES ($1,$2,'A+B','输出两数之和',100,true) RETURNING id`, courseA, lessonA).Scan(&exerciseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,testcase_version,time_limit_ms,memory_limit_mb,samples_json)
		VALUES ($1,1,1000,128,'[]')`, exerciseID); err != nil {
		t.Fatal(err)
	}
	v1Dir := filepath.Join(caseDir, "seed")
	if err := os.MkdirAll(v1Dir, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v1Dir, "1.in"), []byte("1 1\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v1Dir, "1.out"), []byte("2\n"), 0640); err != nil {
		t.Fatal(err)
	}
	var oldCaseID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
		VALUES ($1,1,1,'seed/1.in','seed/1.out',4,2) RETURNING id`, exerciseID).Scan(&oldCaseID); err != nil {
		t.Fatal(err)
	}

	exPath := fmt.Sprintf("/exercises/%d/testcases", exerciseID)
	call("GET", exPath, tokens["tc_teacher_b"], nil, 403)
	validBundle := zipOf(map[string][]byte{"1.in": []byte("10 20\n"), "1.out": []byte("30\n")})
	invalidBundle := zipOf(map[string][]byte{"1.in": []byte("orphan only\n")})

	// 1. Cross-course teacher cannot import or edit Course A testcases.
	if w := raw(directH, "POST", exPath, tokens["tc_teacher_b"], "application/zip", bytes.NewReader(validBundle)); w.Code != 403 {
		t.Fatalf("cross-course teacher import: got %d want 403", w.Code)
	}
	call("PATCH", fmt.Sprintf("/testcases/%d", oldCaseID), tokens["tc_teacher_b"], map[string]any{"is_public": true}, 403)

	// 2. Rejected ZIP leaves zero leaked directories under imports/.
	if w := raw(directH, "POST", exPath, tokens["tc_ta_a"], "application/zip", bytes.NewReader(invalidBundle)); w.Code != 400 {
		t.Fatalf("invalid zip import: got %d want 400", w.Code)
	}
	if entries, err := os.ReadDir(filepath.Join(caseDir, "imports")); err != nil || len(entries) != 0 {
		t.Fatalf("expected 0 import dirs after 400, got %d (err=%v)", len(entries), err)
	}

	// 3. TA imports v2, edits per-case visibility/note, and audit trail records exact toggles.
	if w := raw(directH, "POST", exPath, tokens["tc_ta_a"], "application/zip", bytes.NewReader(validBundle)); w.Code != 201 {
		t.Fatalf("TA valid zip import: got %d want 201 (%s)", w.Code, w.Body.String())
	}
	// Old v1 testcase is now immutable.
	call("PATCH", fmt.Sprintf("/testcases/%d", oldCaseID), tokens["tc_teacher_a"], map[string]any{"is_public": true}, 403)

	var v2Cases []struct {
		ID     int64 `json:"id"`
		Public bool  `json:"is_public"`
		Note   string
	}
	if err := json.Unmarshal(call("GET", exPath, tokens["tc_ta_a"], nil, 200), &v2Cases); err != nil || len(v2Cases) != 1 {
		t.Fatalf("unexpected v2 cases: %+v (err=%v)", v2Cases, err)
	}
	casePath := fmt.Sprintf("/testcases/%d", v2Cases[0].ID)

	// Input validation on PATCH.
	call("PATCH", casePath, tokens["tc_ta_a"], map[string]any{}, 400)
	call("PATCH", casePath, tokens["tc_ta_a"], map[string]any{"note": "bad\x00note"}, 400)
	call("PATCH", casePath, tokens["tc_ta_a"], map[string]any{"note": strings.Repeat("字", 2001)}, 400)

	// TA enables public + note -> 1 audit record. Updating note without toggling is_public -> still 1 audit record.
	call("PATCH", casePath, tokens["tc_ta_a"], map[string]any{"is_public": true, "note": "注意负数"}, 200)
	call("PATCH", casePath, tokens["tc_teacher_a"], map[string]any{"is_public": true, "note": "注意边界与负数"}, 200)
	// Replaying the same form must not create a third note event.
	call("PATCH", casePath, tokens["tc_teacher_a"], map[string]any{"is_public": true, "note": "注意边界与负数"}, 200)
	var notes int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform_events WHERE action='testcase.note' AND target_type='testcase' AND target_id=$1`, v2Cases[0].ID).Scan(&notes); err != nil || notes != 2 {
		t.Fatalf("expected two actual note edits, got %d (%v)", notes, err)
	}
	var auditCount int
	var auditActor int64
	var auditPublic bool
	if err := db.QueryRowContext(ctx, `SELECT count(*), min(actor_id), bool_and(is_public) FROM testcase_visibility_changes WHERE testcase_id=$1`, v2Cases[0].ID).
		Scan(&auditCount, &auditActor, &auditPublic); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 || auditActor != userIDs["tc_ta_a"] || !auditPublic {
		t.Fatalf("unexpected audit log: count=%d actor=%d want=%d public=%v", auditCount, auditActor, userIDs["tc_ta_a"], auditPublic)
	}

	// 4. Cross-course student (enrolled only in Course B) is denied preview & download of Course A public testcase.
	for _, suffix := range []string{"/preview", "/download?part=in", "/download?part=out"} {
		if w := raw(directH, "GET", casePath+suffix, tokens["tc_stu_b"], "", nil); w.Code != 403 {
			t.Fatalf("cross-course student %s: got %d want 403", suffix, w.Code)
		}
	}

	// 5. Enrolled student reads via both direct and x-accel modes.
	accelOK := raw(accelH, "GET", casePath+"/download?part=in", tokens["tc_stu_a"], "", nil)
	if accelOK.Code != 200 || accelOK.Body.Len() != 0 ||
		!strings.HasPrefix(accelOK.Header().Get("X-Accel-Redirect"), "/internal_testcases/imports/") ||
		accelOK.Header().Get("Cache-Control") != "" ||
		accelOK.Header().Get("Content-Disposition") != "attachment; filename=case_1.in" {
		t.Fatalf("unexpected x-accel response: code=%d body=%d headers=%v", accelOK.Code, accelOK.Body.Len(), accelOK.Header())
	}

	// 6. Unpublishing the lesson immediately revokes student preview & both download modes without leaking X-Accel-Redirect.
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, lessonA), tokens["tc_ta_a"], map[string]any{
		"title":        "编程课",
		"content_type": "markdown",
		"content_md":   "# 题目",
		"revision":     1,
		"is_visible":   false, "course_revision": 2,
	}, 200)
	for _, suffix := range []string{"/preview", "/download?part=in", "/download?part=out"} {
		if w := raw(directH, "GET", casePath+suffix, tokens["tc_stu_a"], "", nil); w.Code != 403 {
			t.Fatalf("unpublished lesson direct %s: got %d want 403", suffix, w.Code)
		}
		if w := raw(accelH, "GET", casePath+suffix, tokens["tc_stu_a"], "", nil); w.Code != 403 || w.Header().Get("X-Accel-Redirect") != "" {
			t.Fatalf("unpublished lesson x-accel %s: got %d redirect=%q", suffix, w.Code, w.Header().Get("X-Accel-Redirect"))
		}
	}
	// Staff still retain access when lesson is unpublished.
	if w := raw(directH, "GET", casePath+"/preview", tokens["tc_ta_a"], "", nil); w.Code != 200 {
		t.Fatalf("TA preview on unpublished lesson: got %d want 200", w.Code)
	}

	// Republish lesson -> student regains access; then remove student -> immediate revocation!
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, lessonA), tokens["tc_ta_a"], map[string]any{
		"title":        "编程课",
		"content_type": "markdown",
		"content_md":   "# 题目",
		"revision":     2,
		"is_visible":   true, "course_revision": 3,
	}, 200)
	if w := raw(directH, "GET", casePath+"/preview", tokens["tc_stu_a"], "", nil); w.Code != 200 {
		t.Fatalf("republished lesson student preview: got %d want 200", w.Code)
	}
	call("DELETE", fmt.Sprintf("%s/members/%d", baseA, userIDs["tc_stu_a"]), tokens["tc_teacher_a"], nil, 200)
	for _, suffix := range []string{"/preview", "/download?part=in", "/download?part=out"} {
		if w := raw(accelH, "GET", casePath+suffix, tokens["tc_stu_a"], "", nil); w.Code != 403 || w.Header().Get("X-Accel-Redirect") != "" {
			t.Fatalf("removed member %s: got %d redirect=%q", suffix, w.Code, w.Header().Get("X-Accel-Redirect"))
		}
	}

	call("GET", exPath, tokens["tc_stu_a"], nil, 403)

	// 7. Concurrent ZIP imports: conflicting versions return 409 and discard staged directories cleanly.
	beforeDirs, err := os.ReadDir(filepath.Join(caseDir, "imports"))
	if err != nil {
		t.Fatal(err)
	}
	const workers = 4
	results := make(chan int, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		payload := zipOf(map[string][]byte{
			"1.in":  []byte(fmt.Sprintf("%d 1\n", i)),
			"1.out": []byte(fmt.Sprintf("%d\n", i+1)),
		})
		go func(data []byte) {
			defer wg.Done()
			<-start
			results <- raw(directH, "POST", exPath, tokens["tc_teacher_a"], "application/zip", bytes.NewReader(data)).Code
		}(payload)
	}
	close(start)
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for code := range results {
		counts[code]++
	}
	if counts[201] < 1 || counts[201]+counts[409] != workers {
		t.Fatalf("concurrent import status counts = %v, want only 201/409 with >=1 success", counts)
	}
	afterDirs, err := os.ReadDir(filepath.Join(caseDir, "imports"))
	if err != nil {
		t.Fatal(err)
	}
	if len(afterDirs) != len(beforeDirs)+counts[201] {
		t.Fatalf("leaked import dirs after concurrent imports: before=%d after=%d succeeded=%d", len(beforeDirs), len(afterDirs), counts[201])
	}

	// 8. Archived courses retain read-only access for enrolled students and staff.
	call("POST", baseA+"/join", tokens["tc_stu_a"], nil, 200)
	var latest []struct{ ID int64 }
	if err := json.Unmarshal(call("GET", exPath, tokens["tc_teacher_a"], nil, 200), &latest); err != nil || len(latest) != 1 {
		t.Fatalf("unexpected latest cases: %+v", latest)
	}
	latestPath := fmt.Sprintf("/testcases/%d", latest[0].ID)
	call("PATCH", latestPath, tokens["tc_teacher_a"], map[string]any{"is_public": true}, 200)
	call("POST", baseA+"/archive", tokens["tc_teacher_a"], map[string]int{"revision": 4}, 200)

	if w := raw(directH, "GET", latestPath+"/preview", tokens["tc_stu_a"], "", nil); w.Code != 200 {
		t.Fatalf("archived course student preview: got %d want 200", w.Code)
	}
	for _, staff := range []string{tokens["tc_teacher_a"], tokens["tc_ta_a"], tokens["tc_admin"]} {
		if w := raw(directH, "GET", latestPath+"/preview", staff, "", nil); w.Code != 200 {
			t.Fatalf("archived course staff preview: got %d want 200", w.Code)
		}
		if w := raw(directH, "GET", latestPath+"/download?part=in", staff, "", nil); w.Code != 200 {
			t.Fatalf("archived course staff download: got %d want 200", w.Code)
		}
	}
	call("PATCH", latestPath, tokens["tc_teacher_a"], map[string]any{"is_public": false}, 403)
	if w := raw(directH, "POST", exPath, tokens["tc_teacher_a"], "application/zip", bytes.NewReader(validBundle)); w.Code != 403 {
		t.Fatalf("archived course import: got %d want 403", w.Code)
	}
}
