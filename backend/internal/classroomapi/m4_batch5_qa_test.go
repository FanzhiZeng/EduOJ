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

func TestBatch5StudentPreviewParityRevocationAndReviewMetaQA(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const qaDBName = "eduoj_batch5_qa"
	db, err := sql.Open("pgx", "postgresql:///"+qaDBName+"?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	rdb := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 13})
	defer rdb.Close()
	files := storage.Courseware{Directory: t.TempDir()}
	srv := &classroomapi.Server{
		DB:            db,
		Cache:         rdb,
		SigningKey:    []byte("batch5-qa-signing-key-32-bytes!!"),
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
		{"b5_admin", "admin"},
		{"b5_t1", "user"},
		{"b5_t2", "user"},
		{"b5_ta", "user"},
		{"b5_stu", "user"},
		{"b5_out", "user"},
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

	call := func(method, path, token string, body any, want int) json.RawMessage {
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
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.18.5.%d", (ipSeq.Add(1)%250)+1))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, resp.StatusCode, want, raw)
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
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

	// Setup private invite-code Course A (owned by b5_t1) and Course B (owned by b5_t2).
	courseA := mustID(call("POST", "/courses", tokens["b5_admin"], map[string]string{
		"slug": "b5-course-a", "title": "B5 私有课 A", "teacher": "b5_t1", "visibility": "private", "enrollment_mode": "invite",
	}, 201))
	_ = mustID(call("POST", "/courses", tokens["b5_admin"], map[string]string{
		"slug": "b5-course-b", "title": "B5 课程 B", "teacher": "b5_t2",
	}, 201))
	baseA := fmt.Sprintf("/courses/%d", courseA)
	previewA := baseA + "?view=student"
	call("PUT", baseA+"/members", tokens["b5_t1"], map[string]string{"login": "b5_ta", "role": "ta"}, 200)
	call("POST", baseA+"/students", tokens["b5_ta"], map[string]string{"login": "b5_stu"}, 201)

	// Extract real invite code from teacher view to verify preview NEVER leaks it.
	var teacherDetail struct {
		JoinCode string `json:"join_code"`
		Role     string `json:"role"`
	}
	if err := json.Unmarshal(call("GET", baseA, tokens["b5_t1"], nil, 200), &teacherDetail); err != nil || teacherDetail.JoinCode == "" || teacherDetail.Role != "teacher" {
		t.Fatalf("unexpected teacher detail: %+v", teacherDetail)
	}

	// Build content: visible ch1 + hidden ch2; l1 (visible, asset_visible=false); l2 (under hidden ch2);
	// visible choice (with secret explanation) + hidden choice; visible programming (with restricted languages).
	ch1 := mustID(call("POST", baseA+"/chapters", tokens["b5_ta"], map[string]any{
		"title": "可见章", "sort_order": 1, "is_visible": true, "is_free_preview": false,
	}, 200))
	ch2 := mustID(call("POST", baseA+"/chapters", tokens["b5_ta"], map[string]any{
		"title": "secret-chapter", "sort_order": 2, "is_visible": false, "is_free_preview": false,
	}, 200))
	l1 := mustID(call("POST", baseA+"/lessons", tokens["b5_ta"], map[string]any{
		"title": "隐藏课件课时", "content_type": "markdown", "content_md": "secret-material-body",
		"chapter_id": ch1, "is_visible": true, "asset_visible": false,
	}, 201))
	_ = mustID(call("POST", baseA+"/lessons", tokens["b5_ta"], map[string]any{
		"title": "secret-lesson", "content_type": "markdown", "content_md": "secret-lesson-body",
		"chapter_id": ch2, "is_visible": true, "asset_visible": true,
	}, 201))
	_ = mustID(call("POST", baseA+"/exercises", tokens["b5_ta"], map[string]any{
		"lesson_id": l1, "type": "single_choice", "title": "可见单选", "prompt_md": "选 A",
		"options": []string{"A", "B"}, "correct": []int{0}, "explanation_md": "secret-explanation",
		"max_score": 10, "is_visible": true,
	}, 201))
	_ = mustID(call("POST", baseA+"/exercises", tokens["b5_ta"], map[string]any{
		"lesson_id": l1, "type": "single_choice", "title": "secret-choice", "prompt_md": "隐藏题",
		"options": []string{"A", "B"}, "correct": []int{1}, "max_score": 10, "is_visible": false,
	}, 201))

	var progID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,purpose)
		VALUES($1,$2,'可见编程题','题面',100,true,'graded') RETURNING id`, courseA, l1).Scan(&progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb,allowed_languages) VALUES($1,1000,128,ARRAY['python3'])`, progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problem_templates(exercise_id,language,starter_code) VALUES($1,'python3','print(0)'),($1,'c','/*secret-c-template*/')`, progID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
		VALUES($1,1,1,'1.in','1.out',1,1)`, progID); err != nil {
		t.Fatal(err)
	}

	assertPreviewParity := func(stage string, forbid ...string) {
		t.Helper()
		studentRaw := call("GET", baseA, tokens["b5_stu"], nil, 200)
		if stage == "private-open" || stage == "archived-open" {
			for _, want := range []string{"可见章", "隐藏课件课时", "可见单选", "可见编程题", "print(0)"} {
				if !bytes.Contains(studentRaw, []byte(want)) {
					t.Fatalf("[%s] missing student content %s", stage, want)
				}
			}
		}
		for _, denied := range []string{"", tokens["b5_stu"], tokens["b5_out"], tokens["b5_t2"]} {
			call("GET", previewA, denied, nil, 404)
		}
		for _, actor := range []string{"b5_t1", "b5_ta", "b5_admin"} {
			projected := call("GET", previewA, tokens[actor], nil, 200)
			if string(projected) != string(studentRaw) {
				t.Fatalf("[%s] %s preview differs from student:\ngot:  %s\nwant: %s", stage, actor, projected, studentRaw)
			}
			for _, bad := range append([]string{teacherDetail.JoinCode, "secret-"}, forbid...) {
				if bad != "" && strings.Contains(string(projected), bad) {
					t.Fatalf("[%s] %s preview leaked %q: %s", stage, actor, bad, projected)
				}
			}
		}
		// Calling ?view=student must never mutate real staff role on normal GET /courses/:id.
		var check struct {
			Role string `json:"role"`
		}
		_ = json.Unmarshal(call("GET", baseA, tokens["b5_t1"], nil, 200), &check)
		if check.Role != "teacher" {
			t.Fatalf("[%s] teacher role mutated to %q", stage, check.Role)
		}
	}

	// 1. Private & closed (learning_open=false): preview matches student (0 lessons/exercises, no leaks).
	assertPreviewParity("private-closed", "可见章", "隐藏课件课时", "可见单选", "可见编程题")

	// 2. Archived while closed (learning_open=false, archived_at!=nil): parity holds!
	call("POST", baseA+"/archive", tokens["b5_t1"], map[string]any{"revision": 1}, 200)
	assertPreviewParity("archived-closed", "可见章", "隐藏课件课时")
	call("POST", baseA+"/restore", tokens["b5_t1"], map[string]any{"revision": 2}, 200)

	// 3. Open course (learning_open=true): visible chapter/lesson/exercises shown, hidden material/chapter/choice/unused template stripped!
	call("PATCH", baseA+"/learning-access", tokens["b5_t1"], map[string]any{"learning_open": true, "revision": 3}, 200)
	assertPreviewParity("private-open")

	// 4. Seed one student submission & one TA trial on progID (original max_score=100), then rescale max_score to 250.
	// Review list must preserve original run max_score=100 and distinguish is_trial=true vs false!
	seedSub := func(who string, trial bool, status string, passed int) {
		t.Helper()
		var sid, rid int64
		if err := db.QueryRowContext(ctx, `INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial)
			VALUES($1,$2,$3,'python3','print(1)',$4) RETURNING id`, courseA, progID, uid[who], trial).Scan(&sid); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
			VALUES($1,1,1,1000,128,1,100,$2,$3,$4::jsonb,now()) RETURNING id`,
			sid, status, passed*100, fmt.Sprintf(`[{"case_no":1,"status":"%s"}]`, status)).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE exercise_submissions SET current_run_id=$2 WHERE id=$1`, sid, rid); err != nil {
			t.Fatal(err)
		}
	}
	seedSub("b5_stu", false, "AC", 1)
	seedSub("b5_ta", true, "WA", 0)

	prevRaw := call("POST", fmt.Sprintf("/exercises/%d/grading/preview", progID), tokens["b5_t1"], map[string]any{
		"purpose": "graded", "max_score": 250, "revision": 1, "course_revision": 4,
	}, 200)
	var prev struct {
		Token string `json:"preview_token"`
	}
	_ = json.Unmarshal(prevRaw, &prev)
	call("PATCH", fmt.Sprintf("/exercises/%d/grading", progID), tokens["b5_t1"], map[string]any{
		"purpose": "graded", "max_score": 250, "revision": 1, "course_revision": 4, "reason": "校验原始满分快照", "preview_token": prev.Token,
	}, 200)

	var reviewRows []struct {
		Username string   `json:"username"`
		IsTrial  *bool    `json:"is_trial"`
		Score    *float64 `json:"score"`
		MaxScore int      `json:"max_score"`
	}
	if err := json.Unmarshal(call("GET", baseA+"/submissions", tokens["b5_ta"], nil, 200), &reviewRows); err != nil {
		t.Fatal(err)
	}
	if len(reviewRows) != 2 {
		t.Fatalf("expected 2 review rows, got %+v", reviewRows)
	}
	seen := map[string]bool{}
	for _, r := range reviewRows {
		seen[r.Username] = true
		if r.MaxScore != 100 || r.IsTrial == nil || r.Score == nil {
			t.Fatalf("review row lost original max_score=100 or is_trial: %+v", r)
		}
		if r.Username == "b5_ta" && (!*r.IsTrial || *r.Score != 0) {
			t.Fatalf("expected TA trial score=0, got %+v", r)
		}
		if r.Username == "b5_stu" && (*r.IsTrial || *r.Score != 100) {
			t.Fatalf("expected student formal score=100, got %+v", r)
		}
	}

	if !seen["b5_ta"] || !seen["b5_stu"] {
		t.Fatalf("unexpected reviewers %v", seen)
	}
	// 5. Archived while open (learning_open=true, archived_at!=nil): parity holds!
	call("POST", baseA+"/archive", tokens["b5_t1"], map[string]any{"revision": 5}, 200)
	assertPreviewParity("archived-open")
	call("POST", baseA+"/restore", tokens["b5_t1"], map[string]any{"revision": 6}, 200)

	// 6. Immediate staff role revocation: demote b5_ta -> student, then ?view=student immediately returns 404!
	call("PUT", baseA+"/members", tokens["b5_t1"], map[string]string{"login": "b5_ta", "role": "student"}, 200)
	call("GET", previewA, tokens["b5_ta"], nil, 404)
	// Normal GET /courses/:id now returns real student role for b5_ta.
	var demoted struct {
		Role string `json:"role"`
	}
	_ = json.Unmarshal(call("GET", baseA, tokens["b5_ta"], nil, 200), &demoted)
	if demoted.Role != "student" {
		t.Fatalf("expected demoted TA to read role=student, got %q", demoted.Role)
	}

	// 7. Soft-deleted course returns 404 on ?view=student even for platform admin.
	if _, err := db.ExecContext(ctx, "UPDATE courses SET deleted_at=now() WHERE id=$1", courseA); err != nil {
		t.Fatal(err)
	}
	call("GET", previewA, tokens["b5_admin"], nil, 404)
}
