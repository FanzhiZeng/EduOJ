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
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestM3RejudgeFencingSEVsZeroAndCrossCourseQA(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_rejudge_qa?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 9})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	app := classroomapi.Server{
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("z"), 32),
	}
	srv := httptest.NewTLSServer(app.Handler())
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 8 * time.Second

	const pass = "qa-rejudge-pass-1234"
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	var ipSeq atomic.Int64
	reqDo := func(method, path, token, body string) *http.Response {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, srv.URL+"/api/v1"+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.18.9.%d", (ipSeq.Add(1)%250)+1))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	call := func(method, path, token, body string, want int) json.RawMessage {
		t.Helper()
		resp := reqDo(method, path, token, body)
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

	userIDs := map[string]int64{}
	tokens := map[string]string{}
	for _, name := range []string{"rj_teacher_a", "rj_teacher_b", "rj_ta_a", "rj_stu_a"} {
		var uid int64
		if err := db.QueryRowContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
			VALUES ($1,$2,$1,$3,'user') RETURNING id`, name, name+"@qa.invalid", string(hash)).Scan(&uid); err != nil {
			t.Fatal(err)
		}
		userIDs[name] = uid
		data := call("POST", "/auth/login", "", fmt.Sprintf(`{"login":%q,"password":%q}`, name, pass), 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[name] = login.Token
	}

	var courseA, courseB, lessonA, exA, choiceA int64
	if err := db.QueryRowContext(ctx, `INSERT INTO courses(slug,title,description,created_by,status,learning_open)
		VALUES ('rj-qa-a','重判课 A','', $1,'published',true) RETURNING id`, userIDs["rj_teacher_a"]).Scan(&courseA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO courses(slug,title,description,created_by,status,learning_open)
		VALUES ('rj-qa-b','重判课 B','', $1,'published',true) RETURNING id`, userIDs["rj_teacher_b"]).Scan(&courseB); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO course_members VALUES ($1,$2,'teacher'),($1,$3,'ta'),($1,$4,'student'),($5,$6,'teacher')`,
		courseA, userIDs["rj_teacher_a"], userIDs["rj_ta_a"], userIDs["rj_stu_a"], courseB, userIDs["rj_teacher_b"]); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO lessons(course_id,title,content_md,is_published) VALUES ($1,'课时','# 课',true) RETURNING id`, courseA).Scan(&lessonA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published) VALUES ($1,$2,'求和','',100,true) RETURNING id`, courseA, lessonA).Scan(&exA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES ($1,1000,128)`, exA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
		VALUES ($1,1,1,'a.in','a.out',1,1)`, exA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,type,prompt_md,max_score,choice_config,is_published)
		VALUES ($1,$2,'单选','single_choice','题干',10,'{"options":["A","B"],"correct":[0],"partial_credit":false,"explanation_md":""}'::jsonb,true) RETURNING id`, courseA, lessonA).Scan(&choiceA); err != nil {
		t.Fatal(err)
	}

	sid, run1, err := teaching.Submit(ctx, db, userIDs["rj_stu_a"], exA, "print(1)")
	if err != nil {
		t.Fatal(err)
	}
	c1, ok, err := teaching.ClaimRun(ctx, db, run1, "vm2")
	if err != nil || !ok {
		t.Fatalf("claim run1: ok=%v err=%v", ok, err)
	}
	if wrote, err := teaching.FinishRun(ctx, db, c1, []teaching.CaseResult{{Number: 1, Status: "AC", TimeMS: 2, MemoryKB: 512}}); err != nil || !wrote {
		t.Fatalf("finish run1 AC: wrote=%v err=%v", wrote, err)
	}

	gradeOf := func() int {
		t.Helper()
		var s int
		if err := db.QueryRowContext(ctx, `SELECT score::int FROM exercise_grades WHERE course_id=$1 AND exercise_id=$2 AND user_id=$3`, courseA, exA, userIDs["rj_stu_a"]).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	latestRun := func() int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `SELECT max(id) FROM submission_judge_runs WHERE submission_id=$1`, sid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// 1. Cross-course teacher isolation & input validation.
	call("GET", fmt.Sprintf("/courses/%d/submissions", courseA), tokens["rj_teacher_b"], "", 404)
	call("GET", fmt.Sprintf("/submissions/%d/runs", sid), tokens["rj_teacher_b"], "", 404)
	call("GET", fmt.Sprintf("/submissions/stream?id=%d", sid), tokens["rj_teacher_b"], "", 404)
	call("POST", fmt.Sprintf("/submissions/%d/rejudge", sid), tokens["rj_teacher_b"], `{}`, 403)
	call("POST", fmt.Sprintf("/exercises/%d/rejudge", exA), tokens["rj_teacher_b"], `{}`, 403)
	call("POST", fmt.Sprintf("/exercises/%d/rejudge", choiceA), tokens["rj_teacher_a"], `{}`, 404)
	call("POST", fmt.Sprintf("/submissions/%d/rejudge", sid), tokens["rj_teacher_a"], `{"reason":"bad\u0000"}`, 400)
	call("GET", fmt.Sprintf("/courses/%d/submissions?before=-1", courseA), tokens["rj_teacher_a"], "", 400)
	call("GET", "/submissions/stream?id=0", tokens["rj_stu_a"], "", 400)

	// 2. SE does NOT revoke 100, while valid WA 0 DOES replace current_run_id and drops grade to 0!
	call("POST", fmt.Sprintf("/submissions/%d/rejudge", sid), tokens["rj_ta_a"], `{"reason":"check SE"}`, 202)
	cSE, ok, err := teaching.ClaimRun(ctx, db, latestRun(), "vm2")
	if err != nil || !ok {
		t.Fatalf("claim SE run: ok=%v err=%v", ok, err)
	}
	if wrote, err := teaching.FinishPreparation(ctx, db, cSE, "SE", "sandbox down"); err != nil || !wrote {
		t.Fatalf("finish SE: wrote=%v err=%v", wrote, err)
	}
	if got := gradeOf(); got != 100 {
		t.Fatalf("SE should preserve grade 100, got %d", got)
	}
	listAfterSE := call("GET", fmt.Sprintf("/courses/%d/submissions?exercise=%d", courseA, exA), tokens["rj_ta_a"], "", 200)
	if !bytes.Contains(listAfterSE, []byte(`"status":"SE"`)) || !bytes.Contains(listAfterSE, []byte(`"score":100`)) {
		t.Fatalf("list should show latest status SE with effective score 100, got %s", listAfterSE)
	}

	// Rejudge again -> valid WA 0 MUST replace effective score to 0.
	call("POST", fmt.Sprintf("/submissions/%d/rejudge", sid), tokens["rj_ta_a"], `{"reason":"stricter cases"}`, 202)
	cWA, ok, err := teaching.ClaimRun(ctx, db, latestRun(), "vm3")
	if err != nil || !ok {
		t.Fatalf("claim WA run: ok=%v err=%v", ok, err)
	}
	if wrote, err := teaching.FinishRun(ctx, db, cWA, []teaching.CaseResult{{Number: 1, Status: "WA", TimeMS: 2, MemoryKB: 512}}); err != nil || !wrote {
		t.Fatalf("finish WA: wrote=%v err=%v", wrote, err)
	}
	if got := gradeOf(); got != 0 {
		t.Fatalf("valid WA 0 should replace grade to 0, got %d", got)
	}

	// 3. Rejudge + stale claim_attempt fencing protection: expired vm2 cannot overwrite vm3's AC.
	call("POST", fmt.Sprintf("/submissions/%d/rejudge", sid), tokens["rj_teacher_a"], `{"reason":"fencing"}`, 202)
	run4 := latestRun()
	stale, ok, err := teaching.ClaimRun(ctx, db, run4, "vm2")
	if err != nil || !ok {
		t.Fatalf("claim run4 stale: ok=%v err=%v", ok, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE submission_judge_runs SET lease_expires_at=now()-interval '5 seconds' WHERE id=$1", run4); err != nil {
		t.Fatal(err)
	}
	fresh, ok, err := teaching.ClaimRun(ctx, db, run4, "vm3")
	if err != nil || !ok || fresh.Attempt != stale.Attempt+1 {
		t.Fatalf("takeover run4: ok=%v claim=%+v err=%v", ok, fresh, err)
	}
	if wrote, err := teaching.FinishRun(ctx, db, stale, []teaching.CaseResult{{Number: 1, Status: "WA", TimeMS: 1, MemoryKB: 256}}); err != nil || wrote {
		t.Fatalf("stale FinishRun must be rejected: wrote=%v err=%v", wrote, err)
	}
	if wrote, err := teaching.FinishRun(ctx, db, fresh, []teaching.CaseResult{{Number: 1, Status: "AC", TimeMS: 1, MemoryKB: 256}}); err != nil || !wrote {
		t.Fatalf("fresh FinishRun should succeed: wrote=%v err=%v", wrote, err)
	}
	if got := gradeOf(); got != 100 {
		t.Fatalf("expected grade 100 after fresh AC, got %d", got)
	}

	// 4. SSE on an already-finished submission sends one terminal event and closes immediately.
	resp := reqDo("GET", fmt.Sprintf("/submissions/stream?id=%d", sid), tokens["rj_stu_a"], "")
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected finished SSE headers: %d %v", resp.StatusCode, resp.Header)
	}
	scanner := bufio.NewScanner(resp.Body)
	var dataLines []string
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), "data: ") {
			dataLines = append(dataLines, scanner.Text())
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(dataLines) != 1 || !strings.Contains(dataLines[0], `"status":"AC"`) {
		t.Fatalf("expected single terminal AC event, got %v", dataLines)
	}

	// A zero-byte chunked request is equivalent to omitting the optional reason.
	req, err := http.NewRequest("POST", fmt.Sprintf("%s/api/v1/submissions/%d/rejudge", srv.URL, sid), io.NopCloser(strings.NewReader("")))
	if err != nil {
		t.Fatal(err)
	}
	req.TransferEncoding = []string{"chunked"}
	req.Header.Set("Authorization", "Bearer "+tokens["rj_teacher_a"])
	empty, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	empty.Body.Close()
	if empty.StatusCode != 202 {
		t.Fatalf("empty chunked body got %d", empty.StatusCode)
	}

	// 5. Archived course: staff read-only works, rejudge writes denied.
	if _, err := db.ExecContext(ctx, "UPDATE courses SET status='archived',archived_at=now() WHERE id=$1", courseA); err != nil {
		t.Fatal(err)
	}
	call("GET", fmt.Sprintf("/courses/%d/submissions", courseA), tokens["rj_ta_a"], "", 200)
	call("GET", fmt.Sprintf("/submissions/%d/runs", sid), tokens["rj_ta_a"], "", 200)
	call("POST", fmt.Sprintf("/submissions/%d/rejudge", sid), tokens["rj_teacher_a"], `{}`, 403)
	call("POST", fmt.Sprintf("/exercises/%d/rejudge", exA), tokens["rj_teacher_a"], `{}`, 403)
}
