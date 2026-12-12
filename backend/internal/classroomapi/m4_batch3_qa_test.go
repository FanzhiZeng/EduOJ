package classroomapi_test

import (
	"bufio"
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
	"sync/atomic"
	"testing"
	"time"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestBatch3VisibilityMoveAssetReplaceAndConcurrencyQA(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const qaDBName = "eduoj_batch3_qa"

	db, err := sql.Open("pgx", "postgresql:///"+qaDBName+"?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 11})
	defer cache.Close()
	if err := teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	files := storage.Courseware{Directory: t.TempDir()}
	directSrv := httptest.NewTLSServer((&classroomapi.Server{
		DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("3"), 32), Files: files, FileServeMode: "direct",
	}).Handler())
	defer directSrv.Close()
	accelApp := &classroomapi.Server{
		DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("3"), 32), Files: files, FileServeMode: "x-accel",
	}
	accelH := accelApp.Handler()

	client := directSrv.Client()
	client.Timeout = 8 * time.Second
	var ipSeq atomic.Int64

	doReq := func(method, path, token, mime string, body io.Reader) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, directSrv.URL+"/api/v1"+path, body)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mime != "" {
			req.Header.Set("Content-Type", mime)
		}
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.18.3.%d", (ipSeq.Add(1)%250)+1))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		var reader io.Reader
		mime := ""
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(b)
			mime = "application/json"
		}
		resp := doReq(method, path, token, mime, reader)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, resp.StatusCode, want, raw)
		}
		var out struct{ Data json.RawMessage }
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s invalid json %q: %v", method, path, raw, err)
		}
		return out.Data
	}
	mustID := func(b json.RawMessage) int64 {
		t.Helper()
		var v struct{ ID int64 }
		if err := json.Unmarshal(b, &v); err != nil || v.ID == 0 {
			t.Fatalf("expected non-zero id, got %s", b)
		}
		return v.ID
	}

	const pass = "qa-batch3-password-123"
	adminHash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
		VALUES ('b3_admin','b3_admin@qa.invalid','B3 Admin',$1,'admin') ON CONFLICT(username) DO NOTHING`, string(adminHash)); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	ids := map[string]int64{}
	for _, name := range []string{"b3_admin", "b3_t1", "b3_t2", "b3_ta", "b3_stu"} {
		if name != "b3_admin" {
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

	// Setup Course A (public, open) and Course B (owned by b3_t2).
	courseA := mustID(call("POST", "/courses", tokens["b3_admin"], map[string]string{
		"slug": "b3-course-a", "title": "B3 课程 A", "teacher": "b3_t1", "visibility": "public", "enrollment_mode": "manual",
	}, 201))
	courseB := mustID(call("POST", "/courses", tokens["b3_admin"], map[string]string{
		"slug": "b3-course-b", "title": "B3 课程 B", "teacher": "b3_t2",
	}, 201))
	_ = courseB
	baseA := fmt.Sprintf("/courses/%d", courseA)
	call("PUT", baseA+"/members", tokens["b3_t1"], map[string]string{"login": "b3_ta", "role": "ta"}, 200)
	call("POST", baseA+"/students", tokens["b3_ta"], map[string]string{"login": "b3_stu"}, 201)
	call("PATCH", baseA+"/learning-access", tokens["b3_t1"], map[string]any{"learning_open": true, "revision": 1}, 200)
	// Course A revision is now 2.

	// Create visible Chapter 1 and hidden Chapter 2.
	ch1 := mustID(call("POST", baseA+"/chapters", tokens["b3_ta"], map[string]any{
		"title": "第 1 章", "sort_order": 1, "is_visible": true, "is_free_preview": true,
	}, 200))
	ch2 := mustID(call("POST", baseA+"/chapters", tokens["b3_ta"], map[string]any{
		"title": "第 2 章（隐藏）", "sort_order": 2, "is_visible": false, "is_free_preview": false,
	}, 200))

	// Upload two PDFs (A and B) into Course A.
	uploadPDF := func(name, marker string) int64 {
		t.Helper()
		payload := []byte("%PDF-1.4\n%" + marker + "\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
		resp := doReq("POST", baseA+"/assets?name="+url.QueryEscape(name), tokens["b3_ta"], "application/pdf", bytes.NewReader(payload))
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 201 {
			t.Fatalf("upload %s got %d: %s", name, resp.StatusCode, raw)
		}
		var out struct{ Data json.RawMessage }
		_ = json.Unmarshal(raw, &out)
		return mustID(out.Data)
	}
	pdfA := uploadPDF("a.pdf", "PDF_A")
	pdfB := uploadPDF("b.pdf", "PDF_B")

	// Mount pdfA on both L1 (under ch1, chapter preview) and L2 (unchaptered, non-preview).
	l1 := mustID(call("POST", baseA+"/lessons", tokens["b3_ta"], map[string]any{
		"title": "课时 1", "content_type": "slide_pdf", "asset_id": pdfA, "chapter_id": ch1,
		"is_visible": true, "asset_visible": true, "is_free_preview": false,
	}, 201))
	l2 := mustID(call("POST", baseA+"/lessons", tokens["b3_ta"], map[string]any{
		"title": "课时 2（非试看）", "content_type": "slide_pdf", "asset_id": pdfA,
		"is_visible": true, "asset_visible": true, "is_free_preview": false,
	}, 201))
	lHidden := mustID(call("POST", baseA+"/lessons", tokens["b3_ta"], map[string]any{
		"title": "隐藏课时", "content_type": "markdown", "content_md": "# hidden", "chapter_id": ch2,
		"is_visible": false, "asset_visible": false,
	}, 201))

	// 1. Asset replacement & reuse across L1/L2 in BOTH direct and x-accel modes + cross-course isolation.
	checkAsset := func(mode, path, token string, want int) {
		t.Helper()
		if mode == "direct" {
			resp := doReq("GET", path, token, "", nil)
			defer resp.Body.Close()
			if resp.StatusCode != want {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("direct GET %s: got %d want %d (%s)", path, resp.StatusCode, want, body)
			}
			return
		}
		req := httptest.NewRequest("GET", "https://classroom.test/api/v1"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		accelH.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("x-accel GET %s: got %d want %d (%s)", path, w.Code, want, w.Body.String())
		}
		if want != 200 && w.Header().Get("X-Accel-Redirect") != "" {
			t.Fatalf("x-accel leaked redirect on %d: %s", want, w.Header().Get("X-Accel-Redirect"))
		}
		if want == 200 && !strings.HasPrefix(w.Header().Get("X-Accel-Redirect"), "/internal_uploads/courseware/") {
			t.Fatalf("x-accel missing redirect header on 200")
		}
	}

	l1PdfA := fmt.Sprintf("/lessons/%d/asset?asset_id=%d", l1, pdfA)
	l1PdfB := fmt.Sprintf("/lessons/%d/asset?asset_id=%d", l1, pdfB)
	l2PdfA := fmt.Sprintf("/lessons/%d/asset?asset_id=%d", l2, pdfA)
	barePdfA := fmt.Sprintf("/assets/%d/content", pdfA)

	// Invalid lesson/asset query params -> 400.
	checkAsset("direct", fmt.Sprintf("/lessons/%d/asset?asset_id=0", l1), tokens["b3_stu"], 400)
	checkAsset("direct", fmt.Sprintf("/lessons/%d/asset?asset_id=bad", l1), tokens["b3_stu"], 400)

	// L1 inherits ch1 preview (student & guest allowed); non-preview L2 allows student but denies guest/cross-course teacher;
	// bare /assets/{id}/content denies student/guest/cross-course teacher and only allows Course A staff.
	for _, mode := range []string{"direct", "x-accel"} {
		checkAsset(mode, l1PdfA, tokens["b3_stu"], 200)
		checkAsset(mode, l1PdfA, "", 200)
		checkAsset(mode, l2PdfA, tokens["b3_stu"], 200)
		checkAsset(mode, l2PdfA, "", 403)
		checkAsset(mode, l2PdfA, tokens["b3_t2"], 403) // cross-course teacher denied on non-preview lesson
		checkAsset(mode, barePdfA, tokens["b3_stu"], 403)
		checkAsset(mode, barePdfA, "", 403)
		checkAsset(mode, barePdfA, tokens["b3_t2"], 403)
		checkAsset(mode, barePdfA, tokens["b3_ta"], 200)
	}

	// Replace L1's attachment from pdfA -> pdfB (bumps course revision 2 -> 3).
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, l1), tokens["b3_ta"], map[string]any{
		"title": "课时 1", "content_type": "slide_pdf", "asset_id": pdfB, "chapter_id": ch1,
		"is_visible": true, "asset_visible": true, "is_free_preview": false, "revision": 1, "course_revision": 2,
	}, 200)
	for _, mode := range []string{"direct", "x-accel"} {
		checkAsset(mode, l1PdfA, tokens["b3_stu"], 403) // old pinned link on L1 immediately revoked!
		checkAsset(mode, l1PdfA, "", 403)
		checkAsset(mode, l1PdfB, tokens["b3_stu"], 200) // new attachment on L1 works
		checkAsset(mode, l2PdfA, tokens["b3_stu"], 200) // sibling L2 reusing pdfA is unaffected!
	}

	// 2. Seed a graded programming exercise & a choice exercise under L1, then move L1 to hidden ch2!
	var progID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,purpose)
		VALUES ($1,$2,'移动测试编程题','题面',100,true,'graded') RETURNING id`, courseA, l1).Scan(&progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES ($1,1000,128)`, progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
		VALUES ($1,1,1,'1.in','1.out',1,1)`, progID); err != nil {
		t.Fatal(err)
	}
	choiceID := mustID(call("POST", baseA+"/exercises", tokens["b3_ta"], map[string]any{
		"lesson_id": l1, "title": "移动测试选择题", "prompt_md": "选 A", "type": "single_choice",
		"max_score": 10, "options": []string{"A", "B"}, "correct": []int{0}, "explanation_md": "解析", "is_visible": true,
	}, 201))

	// Cross-course teacher cannot toggle visibility or view Course A my-submissions.
	call("PATCH", fmt.Sprintf("/exercises/%d/visibility", progID), tokens["b3_t2"], map[string]any{"is_visible": false, "course_revision": 3}, 403)
	call("GET", baseA+"/my-submissions", tokens["b3_t2"], nil, 404)
	call("GET", baseA+"/my-submissions?before=0", tokens["b3_stu"], nil, 400)
	call("GET", baseA+"/my-submissions?before=abc", tokens["b3_stu"], nil, 400)

	// R14 check: TA CAN edit max_score on practice choice (10 -> 20), then once upgraded to graded, TA gets 403 on max_score change!
	call("PUT", fmt.Sprintf("/exercises/%d", choiceID), tokens["b3_ta"], map[string]any{
		"lesson_id": l1, "title": "移动测试选择题", "prompt_md": "选 A", "type": "single_choice",
		"max_score": 20, "options": []string{"A", "B"}, "correct": []int{0}, "explanation_md": "解析",
		"is_visible": true, "revision": 1, "course_revision": 3,
	}, 200)
	if _, err := db.ExecContext(ctx, "UPDATE exercises SET purpose='graded' WHERE id=$1", choiceID); err != nil {
		t.Fatal(err)
	}
	call("PUT", fmt.Sprintf("/exercises/%d", choiceID), tokens["b3_ta"], map[string]any{
		"lesson_id": l1, "title": "移动测试选择题", "prompt_md": "选 A", "type": "single_choice",
		"max_score": 30, "options": []string{"A", "B"}, "correct": []int{0}, "explanation_md": "解析",
		"is_visible": true, "revision": 2, "course_revision": 3,
	}, 403)

	// Non-structural lesson edit (title only) succeeds without bumping course_revision!
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, l1), tokens["b3_ta"], map[string]any{
		"title": "课时 1 改名", "content_type": "slide_pdf", "asset_id": pdfB, "chapter_id": ch1,
		"is_visible": true, "asset_visible": true, "is_free_preview": false, "revision": 2, "course_revision": 0,
	}, 200)

	// Move L1 from visible ch1 -> hidden ch2 (bumps course_revision 3 -> 4) and verify audit before/after!
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, l1), tokens["b3_ta"], map[string]any{
		"title": "课时 1 改名", "content_type": "slide_pdf", "asset_id": pdfB, "chapter_id": ch2,
		"is_visible": true, "asset_visible": true, "is_free_preview": false, "revision": 3, "course_revision": 3,
	}, 200)
	var moveAuditOK bool
	if err := db.QueryRowContext(ctx, `SELECT (meta_json->'before'->$2::text->>'counted')='true'
		AND (meta_json->'after'->$2::text->>'counted')='false'
		AND (meta_json->'before'->$3::text->>'counted')='true'
		AND (meta_json->'after'->$3::text->>'counted')='false'
		FROM audit_logs WHERE course_id=$1 AND course_revision=4 AND action='content.visibility' AND target_type='lesson' AND target_id=$4`,
		courseA, fmt.Sprint(progID), fmt.Sprint(choiceID), l1).Scan(&moveAuditOK); err != nil || !moveAuditOK {
		t.Fatalf("lesson move across chapters audit mismatch: ok=%v err=%v", moveAuditOK, err)
	}
	// Student access to L1's PDF B and exercises is immediately blocked.
	checkAsset("direct", l1PdfB, tokens["b3_stu"], 403)
	checkAsset("x-accel", l1PdfB, tokens["b3_stu"], 403)
	call("POST", fmt.Sprintf("/exercises/%d/submissions", choiceID), tokens["b3_stu"], map[string]any{"answer": []int{0}, "revision": 2}, 403)

	// Move L1 back to ch1 (course_revision 4 -> 5), then move choiceID from L1 -> lHidden (5 -> 6) and check exercise move audit!
	call("PUT", fmt.Sprintf("%s/lessons/%d", baseA, l1), tokens["b3_ta"], map[string]any{
		"title": "课时 1 改名", "content_type": "slide_pdf", "asset_id": pdfB, "chapter_id": ch1,
		"is_visible": true, "asset_visible": true, "is_free_preview": false, "revision": 4, "course_revision": 4,
	}, 200)
	call("PUT", fmt.Sprintf("/exercises/%d", choiceID), tokens["b3_ta"], map[string]any{
		"lesson_id": lHidden, "title": "移动测试选择题", "prompt_md": "选 A", "type": "single_choice",
		"max_score": 20, "options": []string{"A", "B"}, "correct": []int{0}, "explanation_md": "解析",
		"is_visible": true, "revision": 2, "course_revision": 5,
	}, 200)
	var exMoveAuditOK bool
	if err := db.QueryRowContext(ctx, `SELECT (meta_json->'before'->$2::text->>'counted')='true'
		AND (meta_json->'after'->$2::text->>'counted')='false'
		FROM audit_logs WHERE course_id=$1 AND course_revision=6 AND action='content.visibility' AND target_type='exercise' AND target_id=$3`,
		courseA, fmt.Sprint(choiceID), choiceID).Scan(&exMoveAuditOK); err != nil || !exMoveAuditOK {
		t.Fatalf("exercise move across lessons audit mismatch: ok=%v err=%v", exMoveAuditOK, err)
	}
	// Move choiceID back to L1 (6 -> 7) for concurrency test below.
	call("PUT", fmt.Sprintf("/exercises/%d", choiceID), tokens["b3_ta"], map[string]any{
		"lesson_id": l1, "title": "移动测试选择题", "prompt_md": "选 A", "type": "single_choice",
		"max_score": 20, "options": []string{"A", "B"}, "correct": []int{0}, "explanation_md": "解析",
		"is_visible": true, "revision": 3, "course_revision": 6,
	}, 200)

	// 3. Deterministic row-lock concurrency: choice submission waiting behind chapter hide MUST be rejected 403!
	lockTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	if _, err := lockTx.ExecContext(ctx, "SELECT id FROM courses WHERE id=$1 FOR UPDATE", courseA); err != nil {
		t.Fatal(err)
	}
	if _, err := lockTx.ExecContext(ctx, "UPDATE chapters SET is_visible=false WHERE id=$1", ch1); err != nil {
		t.Fatal(err)
	}
	choiceDone := make(chan int, 1)
	go func() {
		resp := doReq("POST", fmt.Sprintf("/exercises/%d/submissions", choiceID), tokens["b3_stu"], "application/json", strings.NewReader(`{"answer":[0],"revision":4}`))
		defer resp.Body.Close()
		choiceDone <- resp.StatusCode
	}()
	for {
		var blocked bool
		if err := lockTx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)))").Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case code := <-choiceDone:
			t.Fatalf("choice submission did not wait on course lock, got %d", code)
		case <-ctx.Done():
			t.Fatal("timed out waiting for choice submission lock")
		case <-time.After(10 * time.Millisecond):
		}
		_, _ = lockTx.ExecContext(ctx, "SELECT pg_stat_clear_snapshot()")
	}
	if err := lockTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := <-choiceDone; got != 403 {
		t.Fatalf("stale choice submission after chapter hide got %d, want 403", got)
	}
	var choiceSubs int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM exercise_submissions WHERE exercise_id=$1 AND user_id=$2", choiceID, ids["b3_stu"]).Scan(&choiceSubs); err != nil || choiceSubs != 0 {
		t.Fatalf("stale choice submission persisted: count=%d err=%v", choiceSubs, err)
	}
	// Restore ch1 visible for SSE check.
	if _, err := db.ExecContext(ctx, "UPDATE chapters SET is_visible=true WHERE id=$1", ch1); err != nil {
		t.Fatal(err)
	}

	// 4. R12 SSE: hiding chapter mid-judge still streams status-only to terminal AC; removing student terminates SSE!
	subResp := call("POST", fmt.Sprintf("/exercises/%d/submissions", progID), tokens["b3_stu"], map[string]string{
		"language": "python3", "source_code": "print(7)",
	}, 201)
	var sub1 struct {
		SID int64 `json:"submission_id"`
		Run int64 `json:"run_id"`
	}
	_ = json.Unmarshal(subResp, &sub1)

	sseResp := doReq("GET", fmt.Sprintf("/submissions/stream?id=%d", sub1.SID), tokens["b3_stu"], "", nil)
	defer sseResp.Body.Close()
	if sseResp.StatusCode != 200 || sseResp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected SSE headers: %d %v", sseResp.StatusCode, sseResp.Header)
	}
	scan := bufio.NewScanner(sseResp.Body)
	readEvent := func(want string) {
		t.Helper()
		for scan.Scan() {
			line := scan.Text()
			if strings.HasPrefix(line, "data: ") {
				if !strings.Contains(line, fmt.Sprintf(`"status":"%s"`, want)) {
					t.Fatalf("got SSE %s, want status %s", line, want)
				}
				if strings.Contains(line, "移动测试") || strings.Contains(line, "题面") {
					t.Fatalf("SSE leaked hidden content: %s", line)
				}
				return
			}
		}
		t.Fatalf("SSE closed before %s: err=%v", want, scan.Err())
	}
	readEvent("Pending")
	// Hide chapter while judging is in flight; SSE must still push Judging -> AC and close cleanly.
	if _, err := db.ExecContext(ctx, "UPDATE chapters SET is_visible=false WHERE id=$1", ch1); err != nil {
		t.Fatal(err)
	}
	c1, ok, err := teaching.ClaimRun(ctx, db, sub1.Run, "qa-node")
	if err != nil || !ok {
		t.Fatalf("claim run: ok=%v err=%v", ok, err)
	}
	_ = cache.Publish(ctx, teaching.RunChannel(sub1.Run), "changed").Err()
	readEvent("Judging")
	if wrote, err := teaching.FinishRun(ctx, db, c1, []teaching.CaseResult{{Number: 1, Status: "AC"}}); err != nil || !wrote {
		t.Fatalf("finish run: wrote=%v err=%v", wrote, err)
	}
	_ = cache.Publish(ctx, teaching.RunChannel(sub1.Run), "changed").Err()
	readEvent("AC")
	for scan.Scan() {
	}

	// Second in-flight submission: removing student terminates SSE immediately without pushing AC!
	if _, err := db.ExecContext(ctx, "UPDATE chapters SET is_visible=true WHERE id=$1", ch1); err != nil {
		t.Fatal(err)
	}
	subResp2 := call("POST", fmt.Sprintf("/exercises/%d/submissions", progID), tokens["b3_stu"], map[string]string{
		"language": "python3", "source_code": "print(8)",
	}, 201)
	var sub2 struct {
		SID int64 `json:"submission_id"`
		Run int64 `json:"run_id"`
	}
	_ = json.Unmarshal(subResp2, &sub2)

	sseResp2 := doReq("GET", fmt.Sprintf("/submissions/stream?id=%d", sub2.SID), tokens["b3_stu"], "", nil)
	defer sseResp2.Body.Close()
	scan2 := bufio.NewScanner(sseResp2.Body)
	for scan2.Scan() {
		if strings.HasPrefix(scan2.Text(), "data: ") {
			if !strings.Contains(scan2.Text(), `"status":"Pending"`) {
				t.Fatalf("expected Pending, got %s", scan2.Text())
			}
			break
		}
	}
	call("DELETE", fmt.Sprintf("%s/members/%d", baseA, ids["b3_stu"]), tokens["b3_t1"], nil, 200)
	_ = cache.Publish(ctx, teaching.RunChannel(sub2.Run), "changed").Err()
	for scan2.Scan() {
		if strings.HasPrefix(scan2.Text(), "data: ") {
			t.Fatalf("revoked student still received SSE event: %s", scan2.Text())
		}
	}
}
