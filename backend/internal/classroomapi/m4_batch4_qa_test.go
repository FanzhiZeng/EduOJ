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

func TestBatch4GradingPreviewAuthArchiveAndConcurrencyQA(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const qaDBName = "eduoj_batch4_qa"

	db, err := sql.Open("pgx", "postgresql:///"+qaDBName+"?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	rdb := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 12})
	defer rdb.Close()

	files := storage.Courseware{Directory: t.TempDir()}
	srv := &classroomapi.Server{
		DB:            db,
		Cache:         rdb,
		SigningKey:    []byte("batch4-qa-signing-key-32-bytes!!"),
		Files:         files,
		FileServeMode: "direct",
	}
	ts := httptest.NewTLSServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 8 * time.Second
	var ipSeq atomic.Int64

	hash, err := bcrypt.GenerateFromPassword([]byte("Pass12345!"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	users := []struct {
		name, role string
	}{
		{"b4_admin", "admin"},
		{"b4_t1", "user"},
		{"b4_t2", "user"},
		{"b4_ta", "user"},
		{"b4_s1", "user"},
		{"b4_s2", "user"},
		{"b4_s3", "user"},
		{"b4_s4", "user"},
	}
	uid := map[string]int64{}
	for _, u := range users {
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role,is_active)
			VALUES($1,$2,$3,$4,$5,true) RETURNING id`,
			u.name, u.name+"@example.test", u.name, string(hash), u.role).Scan(&id); err != nil {
			t.Fatal(err)
		}
		uid[u.name] = id
	}

	doReq := func(method, path, token string, body any) *http.Response {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+"/api/v1"+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.18.4.%d", (ipSeq.Add(1)%250)+1))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		resp := doReq(method, path, token, body)
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, resp.StatusCode, want, raw)
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(raw, &env)
		return env.Data
	}
	mustID := func(data json.RawMessage) int64 {
		t.Helper()
		var v struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(data, &v); err != nil || v.ID <= 0 {
			t.Fatalf("expected id in %s", data)
		}
		return v.ID
	}

	tokens := map[string]string{}
	for _, u := range users {
		data := call("POST", "/auth/login", "", map[string]string{"login": u.name, "password": "Pass12345!"}, 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[u.name] = login.Token
	}

	// Setup Course A (owned by b4_t1) and Course B (owned by b4_t2).
	courseA := mustID(call("POST", "/courses", tokens["b4_admin"], map[string]string{
		"slug": "b4-course-a", "title": "B4 课程 A", "teacher": "b4_t1", "visibility": "private", "enrollment_mode": "manual",
	}, 201))
	_ = mustID(call("POST", "/courses", tokens["b4_admin"], map[string]string{
		"slug": "b4-course-b", "title": "B4 课程 B", "teacher": "b4_t2",
	}, 201))
	baseA := fmt.Sprintf("/courses/%d", courseA)
	call("PUT", baseA+"/members", tokens["b4_t1"], map[string]string{"login": "b4_ta", "role": "ta"}, 200)
	for _, s := range []string{"b4_s1", "b4_s2", "b4_s3", "b4_s4"} {
		call("POST", baseA+"/students", tokens["b4_ta"], map[string]string{"login": s}, 201)
	}
	call("PATCH", baseA+"/learning-access", tokens["b4_t1"], map[string]any{"learning_open": true, "revision": 1}, 200)
	// Course A revision is now 2.

	lessonA := mustID(call("POST", baseA+"/lessons", tokens["b4_ta"], map[string]any{
		"title": "第 1 课", "content_type": "markdown", "content_md": "# B4",
		"is_visible": true, "asset_visible": true,
	}, 201))

	// Create two visible practice choice exercises: exWithSub (will get mixed submissions) and exEmpty (0 submissions).
	exWithSub := mustID(call("POST", baseA+"/exercises", tokens["b4_ta"], map[string]any{
		"lesson_id": lessonA, "type": "multiple_choice", "title": "含混合提交的题", "prompt_md": "选 AB",
		"options": []string{"A", "B", "C"}, "correct": []int{0, 1}, "partial_credit": true,
		"max_score": 10, "is_visible": true,
	}, 201))
	exEmpty := mustID(call("POST", baseA+"/exercises", tokens["b4_ta"], map[string]any{
		"lesson_id": lessonA, "type": "single_choice", "title": "零提交练习题", "prompt_md": "选 A",
		"options": []string{"A", "B"}, "correct": []int{0},
		"max_score": 10, "is_visible": true,
	}, 201))

	// Seed a visible graded programming exercise for judge writeback & CE/SE/zero checks.
	var progID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,purpose)
		VALUES($1,$2,'B4 编程题','题面',100,true,'graded') RETURNING id`, courseA, lessonA).Scan(&progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES($1,1000,128)`, progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
		VALUES($1,1,1,'1.in','1.out',1,1),($1,1,2,'2.in','2.out',1,1),($1,1,3,'3.in','3.out',1,1),($1,1,4,'4.in','4.out',1,1)`, progID); err != nil {
		t.Fatal(err)
	}

	// 1. Seed mixed submissions on progID:
	// - b4_s1: 2 valid submissions (1/4=25 and 2/4=50) -> deduplicated to 1 student with best 50
	// - b4_s2: 1 valid CE submission (0/4=0) -> counted as 1 student (real zero!)
	// - b4_s3: 1 SE submission only -> NOT counted in affected_students (absent in gradebook)
	// - b4_s4: 1 AC submission (4/4=100), then REMOVED from course -> NOT counted
	// - b4_admin & b4_t1: trial submissions (is_trial=true) -> NOT counted in affected_students
	seedProgSub := func(userID int64, trial bool, status string, passed int) (int64, int64) {
		t.Helper()
		var sid, rid int64
		if err := db.QueryRowContext(ctx, `INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial)
			VALUES($1,$2,$3,'python3','print(1)',$4) RETURNING id`, courseA, progID, userID, trial).Scan(&sid); err != nil {
			t.Fatal(err)
		}
		var err error
		switch status {
		case "SE":
			err = db.QueryRowContext(ctx, `INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
				VALUES($1,1,1,1000,128,4,100,'SE',NULL,'[]',now()) RETURNING id`, sid).Scan(&rid)
		case "CE":
			err = db.QueryRowContext(ctx, `INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
				VALUES($1,1,1,1000,128,4,100,'CE',0,'[]',now()) RETURNING id`, sid).Scan(&rid)
		default:
			err = db.QueryRowContext(ctx, `INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
				SELECT $1,1,1,1000,128,4,100,$2,round(100::numeric*$3/4,2),
				jsonb_agg(jsonb_build_object('case_no',n,'status',CASE WHEN n<=$3 THEN 'AC' ELSE 'WA' END) ORDER BY n),now()
				FROM generate_series(1,4) n RETURNING id`, sid, status, passed).Scan(&rid)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE exercise_submissions SET current_run_id=$2 WHERE id=$1`, sid, rid); err != nil {
			t.Fatal(err)
		}
		return sid, rid
	}
	seedProgSub(uid["b4_s1"], false, "WA", 1)
	s1BestSid, _ := seedProgSub(uid["b4_s1"], false, "WA", 2)
	seedProgSub(uid["b4_s2"], false, "CE", 0)
	seedProgSub(uid["b4_s3"], false, "SE", 0)
	seedProgSub(uid["b4_s4"], false, "AC", 4)
	seedProgSub(uid["b4_admin"], true, "AC", 4)
	seedProgSub(uid["b4_t1"], true, "AC", 4)

	// Remove b4_s4 from Course A.
	call("DELETE", fmt.Sprintf("%s/members/%d", baseA, uid["b4_s4"]), tokens["b4_t1"], nil, 200)

	// Cross-course teacher (b4_t2) denied on all grading & gradebook endpoints.
	progPlan := fmt.Sprintf("/exercises/%d/grading", progID)
	call("POST", progPlan+"/preview", tokens["b4_t2"], map[string]any{"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2}, 403)
	call("PATCH", progPlan, tokens["b4_t2"], map[string]any{"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2, "reason": "x"}, 403)
	call("GET", baseA+"/gradebook/matrix", tokens["b4_t2"], nil, 404)
	call("GET", baseA+"/gradebook.csv", tokens["b4_t2"], nil, 404)
	call("GET", baseA+"/gradebook", tokens["b4_t2"], nil, 404)

	// Preview on progID: affected_students must be exactly 2 (b4_s1=50->100, b4_s2=0->0); no names/source leaked.
	prevRaw := call("POST", progPlan+"/preview", tokens["b4_t1"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2,
	}, 200)
	for _, leak := range []string{"b4_s1", "b4_s2", "b4_s4", "b4_admin", "print(1)"} {
		if strings.Contains(string(prevRaw), leak) {
			t.Fatalf("preview leaked sensitive data %q: %s", leak, prevRaw)
		}
	}
	var prev struct {
		Token  string `json:"preview_token"`
		Impact struct {
			HasSubmissions bool `json:"has_submissions"`
			Students       int  `json:"affected_students"`
			OldTotal       int  `json:"old_max_total"`
			NewTotal       int  `json:"new_max_total"`
			Examples       []struct {
				Before float64 `json:"before"`
				After  float64 `json:"after"`
			} `json:"examples"`
		} `json:"impact"`
	}
	if err := json.Unmarshal(prevRaw, &prev); err != nil {
		t.Fatal(err)
	}
	if !prev.Impact.HasSubmissions || prev.Impact.Students != 2 || prev.Impact.OldTotal != 100 || prev.Impact.NewTotal != 200 || len(prev.Impact.Examples) != 2 {
		t.Fatalf("unexpected impact: %s", prevRaw)
	}
	if prev.Impact.Examples[0].Before != 50 || prev.Impact.Examples[0].After != 100 || prev.Impact.Examples[1].Before != 0 || prev.Impact.Examples[1].After != 0 {
		t.Fatalf("unexpected examples: %s", prevRaw)
	}

	// 2. Preview token reuse across actor (admin using teacher's token) & across exercise (teacher using prog token on exWithSub) -> 409.
	call("PATCH", progPlan, tokens["b4_admin"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2, "reason": "跨人重用", "preview_token": prev.Token,
	}, 409)
	call("PATCH", fmt.Sprintf("/exercises/%d/grading", exWithSub), tokens["b4_t1"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2, "reason": "跨题重用", "preview_token": prev.Token,
	}, 409)

	// Input validation: unchanged rule -> 400, >500-rune reason or NUL -> 400.
	call("POST", progPlan+"/preview", tokens["b4_t1"], map[string]any{
		"purpose": "graded", "max_score": 100, "revision": 1, "course_revision": 2,
	}, 400)
	call("PATCH", progPlan, tokens["b4_t1"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2, "reason": strings.Repeat("因", 501), "preview_token": prev.Token,
	}, 400)

	// 3. In-flight rejudge writeback invalidates the preview token (409).
	var rejudgeRunID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,trigger_type,triggered_by,rejudge_reason,requested_at)
		VALUES($1,1,1,1000,128,4,100,'Pending','rejudge',$2,'QA 重判测试',now()) RETURNING id`, s1BestSid, uid["b4_t1"]).Scan(&rejudgeRunID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO judge_jobs(run_id) VALUES($1)`, rejudgeRunID); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := teaching.ClaimRun(ctx, db, rejudgeRunID, "vm2")
	if err != nil || !ok {
		t.Fatalf("claim rejudge run: ok=%v err=%v", ok, err)
	}
	finished, err := teaching.FinishRun(ctx, db, claim, []teaching.CaseResult{
		{Number: 1, Status: "AC"}, {Number: 2, Status: "AC"}, {Number: 3, Status: "AC"}, {Number: 4, Status: "AC"},
	})
	if err != nil || !finished {
		t.Fatalf("finish rejudge run: finished=%v err=%v", finished, err)
	}
	// Teacher's previous preview token (for b4_s1=50->100) must now be rejected with 409 because b4_s1 became 100->200!
	call("PATCH", progPlan, tokens["b4_t1"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2, "reason": "判题写回后旧令牌", "preview_token": prev.Token,
	}, 409)

	// 4. Platform admin (non-member) previews & saves progID max_score=200 (course_revision 2 -> 3, exercise rev 1 -> 2),
	// and admin's scope=mine shows admin's own trial score (200) without entering class matrix/CSV.
	adminPrevRaw := call("POST", progPlan+"/preview", tokens["b4_admin"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2,
	}, 200)
	var adminPrev struct {
		Token string `json:"preview_token"`
	}
	_ = json.Unmarshal(adminPrevRaw, &adminPrev)
	call("PATCH", progPlan, tokens["b4_admin"], map[string]any{
		"purpose": "graded", "max_score": 200, "revision": 1, "course_revision": 2, "reason": "管理员统一调整满分", "preview_token": adminPrev.Token,
	}, 200)

	// Verify class matrix, CSV, legacy /gradebook, and admin scope=mine agree completely.
	matrixRaw := call("GET", baseA+"/gradebook/matrix", tokens["b4_admin"], nil, 200)
	if strings.Contains(string(matrixRaw), "b4_admin") || strings.Contains(string(matrixRaw), "b4_s4") {
		t.Fatalf("class matrix leaked admin or removed student: %s", matrixRaw)
	}
	var matrix struct {
		Class   bool     `json:"class_view"`
		Max     int      `json:"max_total"`
		Average *float64 `json:"average"`
		Rows    []struct {
			Username string             `json:"username"`
			Scores   map[string]float64 `json:"scores"`
			Total    float64            `json:"total"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(matrixRaw, &matrix); err != nil {
		t.Fatal(err)
	}
	if !matrix.Class || matrix.Max != 200 || len(matrix.Rows) != 3 {
		t.Fatalf("unexpected class matrix summary: %s", matrixRaw)
	}
	progKey := fmt.Sprintf("%d", progID)
	for _, row := range matrix.Rows {
		score, has := row.Scores[progKey]
		switch row.Username {
		case "b4_s1":
			if !has || score != 200 || row.Total != 200 {
				t.Fatalf("b4_s1 unexpected: %+v", row)
			}
		case "b4_s2":
			if !has || score != 0 || row.Total != 0 {
				t.Fatalf("b4_s2 real zero must be present as 0: %+v", row)
			}
		case "b4_s3":
			if has || row.Total != 0 {
				t.Fatalf("b4_s3 SE-only must stay absent: %+v", row)
			}
		}
	}
	adminMineRaw := call("GET", baseA+"/gradebook/matrix?scope=mine", tokens["b4_admin"], nil, 200)
	if !strings.Contains(string(adminMineRaw), `"trial_view":true`) || !strings.Contains(string(adminMineRaw), `"total":200`) {
		t.Fatalf("admin scope=mine missing trial mark: %s", adminMineRaw)
	}
	csvResp := doReq("GET", baseA+"/gradebook.csv", tokens["b4_admin"], nil)
	csvBytes, _ := io.ReadAll(csvResp.Body)
	csvResp.Body.Close()
	if csvResp.StatusCode != 200 {
		t.Fatalf("csv status %d", csvResp.StatusCode)
	}
	csvText := string(csvBytes)
	if strings.Contains(csvText, "b4_admin") || strings.Contains(csvText, "b4_s4") || !strings.Contains(csvText, "b4_s2,b4_s2,,,0,0") || !strings.Contains(csvText, "b4_s3,b4_s3,,,,0") {
		t.Fatalf("unexpected csv: %s", csvText)
	}

	// 5. Archived course blocks both preview and patch for teacher & admin, while keeping gradebook readable.
	call("POST", baseA+"/archive", tokens["b4_t1"], map[string]any{"revision": 3}, 200)
	for _, actor := range []string{"b4_t1", "b4_admin"} {
		call("POST", progPlan+"/preview", tokens[actor], map[string]any{"purpose": "practice", "max_score": 200, "revision": 2, "course_revision": 4}, 403)
		call("PATCH", progPlan, tokens[actor], map[string]any{"purpose": "practice", "max_score": 200, "revision": 2, "course_revision": 4, "reason": "归档禁写"}, 403)
	}
	call("GET", baseA+"/gradebook/matrix", tokens["b4_s1"], nil, 200)
	call("GET", baseA+"/gradebook", tokens["b4_s1"], nil, 200)
	// Restore course A -> revision becomes 5 (archive bumped 3->4, restore bumps 4->5).
	call("POST", baseA+"/restore", tokens["b4_t1"], map[string]any{"revision": 4}, 200)

	// 6. Zero-submission exercise: bogus preview_token -> 409; empty token + empty reason -> 200!
	emptyPlan := fmt.Sprintf("/exercises/%d/grading", exEmpty)
	call("PATCH", emptyPlan, tokens["b4_ta"], map[string]any{
		"purpose": "practice", "max_score": 15, "revision": 1, "course_revision": 5, "preview_token": "bogus",
	}, 409)
	call("PATCH", emptyPlan, tokens["b4_ta"], map[string]any{
		"purpose": "practice", "max_score": 15, "revision": 1, "course_revision": 5,
	}, 200)
	// Course A revision is now 6; exEmpty revision is 2 (still practice, max_score=15).

	// 7. Deterministic concurrency: TA stale ChoiceEditor PUT & TA stale PATCH racing behind Teacher promoting exEmpty to graded!
	lockTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	var lockedID int64
	if err := lockTx.QueryRowContext(ctx, "SELECT id FROM courses WHERE id=$1 FOR UPDATE", courseA).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}

	type result struct {
		code int
		body string
	}
	taPutCh := make(chan result, 1)
	taPatchCh := make(chan result, 1)
	go func() {
		resp := doReq("PUT", fmt.Sprintf("/exercises/%d", exEmpty), tokens["b4_ta"], map[string]any{
			"lesson_id": lessonA, "type": "single_choice", "title": "零提交练习题", "prompt_md": "选 A",
			"options": []string{"A", "B"}, "correct": []int{0},
			"max_score": 25, "is_visible": true, "revision": 2, "course_revision": 6,
		})
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		taPutCh <- result{resp.StatusCode, string(b)}
	}()
	go func() {
		resp := doReq("PATCH", emptyPlan, tokens["b4_ta"], map[string]any{
			"purpose": "practice", "max_score": 25, "revision": 2, "course_revision": 6,
		})
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		taPatchCh <- result{resp.StatusCode, string(b)}
	}()

	// Wait briefly until both TA requests are blocked behind courses FOR UPDATE, then promote exEmpty to graded and commit.
	bothWaiting := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=$1 AND wait_event_type='Lock'`, qaDBName).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= 2 {
			bothWaiting = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !bothWaiting {
		t.Fatal("TA requests did not both wait")
	}
	if _, err := lockTx.ExecContext(ctx, `UPDATE exercises SET purpose='graded', max_score=30, grading_rule_version=grading_rule_version+1 WHERE id=$1`, exEmpty); err != nil {
		t.Fatal(err)
	}
	if _, err := lockTx.ExecContext(ctx, `UPDATE courses SET revision=revision+1 WHERE id=$1`, courseA); err != nil {
		t.Fatal(err)
	}
	if err := lockTx.Commit(); err != nil {
		t.Fatal(err)
	}

	putRes := <-taPutCh
	patchRes := <-taPatchCh
	if putRes.code != 403 {
		t.Fatalf("TA stale PUT after teacher promotion: got %d want 403 (%s)", putRes.code, putRes.body)
	}
	if patchRes.code != 403 {
		t.Fatalf("TA stale PATCH after teacher promotion: got %d want 403 (%s)", patchRes.code, patchRes.body)
	}
	var finalPurpose string
	var finalMax int
	if err := db.QueryRowContext(ctx, "SELECT purpose, max_score FROM exercises WHERE id=$1", exEmpty).Scan(&finalPurpose, &finalMax); err != nil {
		t.Fatal(err)
	}
	if finalPurpose != "graded" || finalMax != 30 {
		t.Fatalf("expected promoted graded/30 to remain intact, got %s/%d", finalPurpose, finalMax)
	}

	// Hold the last worker write, after FinishRun has updated the *first* run
	// but before commit. Its submission already refers to this run.
	_, firstRun, err := teaching.Submit(ctx, db, uid["b4_s3"], progID, "print(4)")
	if err != nil {
		t.Fatal(err)
	}
	first, ok, err := teaching.ClaimRun(ctx, db, firstRun, "vm2")
	if err != nil || !ok {
		t.Fatal("claim", err)
	}
	plan := map[string]any{"purpose": "graded", "max_score": 150, "revision": 2, "course_revision": 7}
	raw := call("POST", progPlan+"/preview", tokens["b4_t1"], plan, 200)
	if err = json.Unmarshal(raw, &prev); err != nil || prev.Token == "" || prev.Impact.Students != 2 {
		t.Fatalf("before first result: %s (%v)", raw, err)
	}
	plan["preview_token"], plan["reason"] = prev.Token, "首次判题并发"
	gate, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback()
	var blocker int
	if err = gate.QueryRowContext(ctx, "SELECT pg_backend_pid() FROM judge_jobs WHERE run_id=$1 FOR UPDATE", firstRun).Scan(&blocker); err != nil {
		t.Fatal(err)
	}
	waitForBlocked := func(pid int) int {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			var waiting int
			err := db.QueryRowContext(ctx, "SELECT pid FROM pg_stat_activity WHERE datname=$1 AND $2::int=ANY(pg_blocking_pids(pid))", qaDBName, pid).Scan(&waiting)
			if err == nil {
				return waiting
			}
			if err != sql.ErrNoRows {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no database session blocked by %d", pid)
		return 0
	}
	done := make(chan error, 1)
	go func() {
		wrote, e := teaching.FinishRun(ctx, db, first, []teaching.CaseResult{{Number: 1, Status: "AC"}, {Number: 2, Status: "AC"}, {Number: 3, Status: "AC"}, {Number: 4, Status: "AC"}})
		if !wrote && e == nil {
			e = fmt.Errorf("worker lost claim")
		}
		done <- e
	}()
	worker := waitForBlocked(blocker)
	payload, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "PATCH", ts.URL+"/api/v1"+progPlan, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tokens["b4_t1"])
	req.Header.Set("Content-Type", "application/json")
	status := make(chan int, 1)
	go func() {
		resp, e := client.Do(req)
		if e != nil {
			status <- 0
			return
		}
		defer resp.Body.Close()
		status <- resp.StatusCode
	}()
	waitForBlocked(worker)
	if err = gate.Commit(); err != nil {
		t.Fatal(err)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if code := <-status; code != 409 {
		t.Fatalf("expected stale plan conflict after first judgement, got %d", code)
	}
	raw = call("POST", progPlan+"/preview", tokens["b4_t1"], plan, 200)
	if err = json.Unmarshal(raw, &prev); err != nil || prev.Impact.Students != 3 {
		t.Fatalf("after first result: %s (%v)", raw, err)
	}

	// Verify audit trail for grading changes recorded both admin and TA actions with reasons.
	var auditCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_logs WHERE course_id=$1 AND action='exercise.grading'`, courseA).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 2 {
		t.Fatalf("expected 2 exercise.grading audit logs, got %d", auditCount)
	}
}
