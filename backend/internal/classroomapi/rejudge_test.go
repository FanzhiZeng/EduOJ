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
	"sync"
	"testing"
	"time"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/teaching"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestRejudgeAndStream(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_rejudge?host="+dir+"&user=eduoj_test")
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(err)
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 8})
	defer cache.Close()
	ctx := context.Background()
	must(teaching.Migrate(ctx, db))
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); must(err) }
	hash, err := bcrypt.GenerateFromPassword([]byte("demo-pass-1234"), 4)
	must(err)
	for _, name := range []string{"teacher", "student", "assistant", "outsider"} {
		exec("INSERT INTO users(username,email,display_name,password_hash,global_role) VALUES($1,$2,$1,$3,'user')", name, name+"@test.invalid", string(hash))
	}
	exec(`INSERT INTO courses(slug,title,description,created_by,status,learning_open) VALUES('test','lab','',1,'published',true);
 INSERT INTO course_members VALUES(1,1,'teacher'),(1,2,'student'),(1,3,'ta');
 INSERT INTO lessons(course_id,title,content_md,is_visible) VALUES(1,'lesson','',true);
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,purpose) VALUES(1,1,'add','',100,true,'graded');
 INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES(1,1000,128);
 INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
 SELECT 1,v,n,'hidden.in','hidden.out',1,1 FROM generate_series(1,2) v,generate_series(1,10) n`)
	app := classroomapi.Server{DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("r"), 32)}
	server := httptest.NewTLSServer(app.Handler())
	defer server.Close()
	client := server.Client()
	client.Timeout = 8 * time.Second
	tokens := map[string]string{}
	request := func(method, path, who, body string) (*http.Response, error) {
		req, e := http.NewRequest(method, server.URL+"/api/v1"+path, strings.NewReader(body))
		if e != nil {
			return nil, e
		}
		if who != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[who])
		}
		return client.Do(req)
	}
	call := func(method, path, who, body string, want int) string {
		t.Helper()
		resp, e := request(method, path, who, body)
		must(e)
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		must(e)
		if resp.StatusCode != want {
			t.Fatalf("%s %s %s got %d want %d %s", who, method, path, resp.StatusCode, want, raw)
		}
		return string(raw)
	}
	for _, name := range []string{"teacher", "student", "assistant", "outsider"} {
		var login struct {
			Data struct {
				Token string `json:"access_token"`
			}
		}
		must(json.Unmarshal([]byte(call("POST", "/auth/login", "", "{\"login\":\""+name+"\",\"password\":\"demo-pass-1234\"}", 200)), &login))
		tokens[name] = login.Data.Token
	}
	finish := func(c teaching.Claim, n int) {
		results := make([]teaching.CaseResult, 10)
		for i := range results {
			status := "AC"
			if i >= n {
				status = "WA"
			}
			results[i] = teaching.CaseResult{Number: i + 1, Status: status}
		}
		ok, e := teaching.FinishRun(ctx, db, c, results)
		must(e)
		if !ok {
			t.Fatal("write rejected")
		}
	}
	claim := func(run int64) teaching.Claim {
		c, ok, e := teaching.ClaimRun(ctx, db, run, "vm3")
		must(e)
		if !ok {
			t.Fatal("claim failed")
		}
		return c
	}
	latest := func(sid int64) int64 {
		var run int64
		must(db.QueryRow("SELECT max(id) FROM submission_judge_runs WHERE submission_id=$1", sid).Scan(&run))
		return run
	}
	grade := func(want int) {
		t.Helper()
		var score int
		must(db.QueryRow("SELECT score::int FROM exercise_grades WHERE user_id=2").Scan(&score))
		if score != want {
			t.Fatalf("got %d want %d", score, want)
		}
	}
	for i := 0; i < 2; i++ {
		_, run, e := teaching.Submit(ctx, db, 2, 1, "print(42)")
		must(e)
		finish(claim(run), 8+i)
	}
	const matrix = "/courses/1/gradebook/matrix"
	const export = "/courses/1/gradebook.csv"
	checkGrade := func(want int) {
		t.Helper()
		var out struct {
			Data struct {
				Average float64 `json:"average"`
				Rows    []struct {
					Total float64 `json:"total"`
				} `json:"rows"`
			}
		}
		must(json.Unmarshal([]byte(call("GET", matrix, "teacher", "", 200)), &out))
		if len(out.Data.Rows) != 1 || out.Data.Average != float64(want) || out.Data.Rows[0].Total != float64(want) {
			t.Fatalf("unexpected matrix %+v", out)
		}
	}
	grade(90)
	checkGrade(90)
	var trial bool
	must(db.QueryRow("SELECT is_trial FROM exercise_submissions WHERE id=1").Scan(&trial))
	if trial {
		t.Fatal("student submission incorrectly marked as trial")
	}
	call("GET", matrix, "outsider", "", 404)
	call("GET", export, "outsider", "", 404)
	call("GET", export, "student", "", 403)
	call("GET", matrix, "", "", 401)
	// A single platform user can have four different course roles.
	exec(`INSERT INTO courses(slug,title,description,created_by,status) VALUES
 ('roster-b','B','',1,'published'),('roster-c','C','',3,'published'),('roster-d','D','',1,'published');
 UPDATE courses SET visibility='public' WHERE slug='roster-d';
 INSERT INTO course_members VALUES(2,1,'teacher'),(2,3,'student'),(3,3,'teacher'),(4,1,'teacher')`)
	if !strings.Contains(call("GET", "/me", "assistant", "", 200), `"global_role":"user"`) {
		t.Fatal("unexpected platform role")
	}
	for i, role := range []string{"ta", "student", "teacher", "guest"} {
		base := fmt.Sprintf("/courses/%d", i+1)
		if !strings.Contains(call("GET", base, "assistant", "", 200), `"role":"`+role+`"`) {
			t.Fatalf("wrong role for %s", base)
		}
		switch role {
		case "ta", "teacher":
			call("GET", base+"/gradebook.csv", "assistant", "", 200)
		case "student":
			call("GET", base+"/gradebook.csv", "assistant", "", 403)
			if !strings.Contains(call("GET", base+"/gradebook/matrix", "assistant", "", 200), `"class_view":false`) {
				t.Fatal("student saw class view")
			}
		case "guest":
			call("GET", base+"/gradebook/matrix", "assistant", "", 404)
			call("GET", base+"/gradebook.csv", "assistant", "", 404)
		}
	}
	call("GET", "/admin/users", "assistant", "", 403)
	call("GET", "/courses/4/gradebook/matrix", "", "", 401)
	exec("UPDATE oj_problems SET testcase_version=2; UPDATE exercises SET grading_rule_version=2")
	const batch = "/exercises/1/rejudge"
	const single = "/submissions/1/rejudge"
	const history = "/submissions/1/runs"
	const stream = "/submissions/stream?id=1"
	const list = "/courses/1/submissions"
	call("POST", batch, "student", "{}", 403)
	call("POST", single, "outsider", "{}", 403)
	call("GET", history, "outsider", "", 404)
	call("GET", list, "student", "", 404)
	call("GET", stream, "outsider", "", 404)
	call("GET", stream, "", "", 401)
	call("POST", single, "teacher", `{"reason":"`+strings.Repeat("长", 501)+`"}`, 400)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, e := request("POST", single, "assistant", `{"reason":"updated"}`)
			if e != nil {
				t.Error(e)
				return
			}
			defer resp.Body.Close()
			codes <- resp.StatusCode
		}()
	}
	wg.Wait()
	close(codes)
	seen := map[int]int{}
	for code := range codes {
		seen[code]++
	}
	if seen[202] != 1 || seen[409] != 1 {
		t.Fatalf("unexpected concurrent results %v", seen)
	}
	call("POST", batch, "teacher", "{}", 409)
	if latest(2) != 2 {
		t.Fatal("partially enqueued batch")
	}
	failed := claim(latest(1))
	ok, e := teaching.FinishPreparation(ctx, db, failed, "SE", "offline")
	must(e)
	if !ok {
		t.Fatal("SE failed")
	}
	grade(90)
	if !strings.Contains(call("GET", "/submissions/1", "student", "", 200), `"run_id":1`) {
		t.Fatal("SE displaced score")
	}
	if !strings.Contains(call("POST", batch, "teacher", `{"reason":"adjusted"}`, 202), `"queued":2`) {
		t.Fatal("missing jobs")
	}
	grade(90)
	checkGrade(90)
	rows := call("GET", list+"?student=stud&exercise=1&status=Pending&language=python3", "assistant", "", 200)
	if strings.Count(rows, `"username":"student"`) != 2 || strings.Contains(rows, "print(42)") {
		t.Fatal(rows)
	}
	resp, e := request("GET", stream, "student", "")
	must(e)
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.Status)
	}
	scan := bufio.NewScanner(resp.Body)
	event := func(status string) {
		t.Helper()
		for scan.Scan() {
			if strings.HasPrefix(scan.Text(), "data: ") {
				if !strings.Contains(scan.Text(), fmt.Sprintf(`"status":"%s"`, status)) {
					t.Fatal(scan.Text())
				}
				return
			}
		}
		t.Fatalf("missing %s: %v", status, scan.Err())
	}
	event("Pending")
	run := latest(1)
	notify := func() { must(cache.Publish(ctx, teaching.RunChannel(run), "changed").Err()) }
	c := claim(run)
	notify()
	event("Judging")
	finish(c, 10)
	notify()
	event("AC")
	for scan.Scan() {
	}
	must(scan.Err())
	finish(claim(latest(2)), 7)
	grade(100)
	checkGrade(100)
	staff := call("GET", history, "assistant", "", 200)
	for _, want := range []string{`"reason":"adjusted"`, `"triggered_by":"assistant"`, `"grading_rule_version":2`, `"testcase_version":1`, `"testcase_version":2`, "print(42)", `"status":"SE"`} {
		if !strings.Contains(staff, want) {
			t.Fatalf("missing %s in %s", want, staff)
		}
	}
	own := call("GET", history, "student", "", 200)
	if strings.Contains(own, "adjusted") || strings.Contains(own, "hidden.in") || strings.Count(own, `"run_id"`) != 3 {
		t.Fatal(own)
	}
	exec(`INSERT INTO course_members VALUES(1,4,'student');
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_visible,type,choice_config,purpose)
 VALUES(1,1,'choice','',5,true,'single_choice','{}','graded'),(1,1,'draft','',100,false,'single_choice','{}','graded');
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result,is_trial) VALUES
 (1,2,2,'{"score":2.5,"max_score":5,"status":"partial"}',false),
 (1,2,2,'{"score":0,"max_score":5,"status":"incorrect"}',false),
 (1,2,4,'{"score":0,"max_score":5,"status":"incorrect"}',false),
 (1,2,1,'{"score":5,"max_score":5,"status":"correct"}',true)`)
	overview := call("GET", matrix, "assistant", "", 200)
	for _, part := range []string{`"average":51.25`, `"max_total":105`, `"1":50`, `"total":102.5`} {
		if !strings.Contains(overview, part) {
			t.Fatalf("missing %s from %s", part, overview)
		}
	}
	if strings.Contains(overview, "draft") || strings.Contains(overview, "teacher") {
		t.Fatal(overview)
	}
	mine := call("GET", matrix, "student", "", 200)
	if strings.Contains(mine, "outsider") || strings.Contains(mine, "average") || strings.Contains(mine, "pass_rates") {
		t.Fatal(mine)
	}
	personal := call("GET", matrix+"?scope=mine", "teacher", "", 200)
	if !strings.Contains(personal, `"total":5`) || strings.Contains(personal, "outsider") {
		t.Fatal(personal)
	}
	csv := call("GET", export, "assistant", "", 200)
	if !strings.Contains(csv, "student,student,100,2.5,102.5") || !strings.Contains(csv, "outsider,outsider,,0,0") {
		t.Fatal(csv)
	}
	t.Run("GradingImpactAndReports", func(t *testing.T) { verifyGrading(t, db, call) })
	t.Run("ChapterGrading", func(t *testing.T) { verifyChapterGrading(t, db, call) })
	exec("DELETE FROM course_members WHERE user_id=2 AND course_id=1")
	call("GET", matrix, "student", "", 404)
	if strings.Contains(call("GET", export, "teacher", "", 200), "student,student") {
		t.Fatal("removed student exported")
	}
	call("GET", stream, "student", "", 404)
	call("GET", history, "student", "", 404)
	call("GET", "/submissions/1", "student", "", 404)
	exec("UPDATE courses SET status='archived',archived_at=now()")
	call("POST", batch, "teacher", "{}", 403)
	call("GET", export, "teacher", "", 200)
	exec("UPDATE courses SET deleted_at=now()")
	call("GET", export, "teacher", "", 404)
}
