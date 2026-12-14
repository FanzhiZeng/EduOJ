package classroomapi_test

import (
	"bytes"
	"context"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/monitor"
	"encoding/json"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestJudgeQueueReadOnly(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("fixture-only"), bcrypt.MinCost)
	must(`INSERT INTO users(username,email,display_name,password_hash,global_role) VALUES
 ('admin','admin@test.invalid','admin',$1,'admin'),('teacher','teacher@test.invalid','teacher',$1,'user')`, string(hash))
	must(`INSERT INTO courses(slug,title,created_by) VALUES ('alg','算法基础',1);
 INSERT INTO course_members VALUES(1,2,'teacher');
 INSERT INTO lessons(course_id,title,content_md) VALUES (1,'lesson','');
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score) VALUES(1,1,'Two Sum','hidden prompt',100);
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial,created_at)
 SELECT 1,1,2,'python3','secret code',true,now()-CASE WHEN n=1 THEN interval '70s' WHEN n=2 THEN interval '2d' ELSE interval '0s' END FROM generate_series(1,9) n;
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,
   status,claimed_by,lease_expires_at,finished_at,score,case_results_json,compile_output)
 SELECT n,1,1,1000,128,1,100,st,node,now()+lease,now()-age,
   CASE WHEN st IN ('CE','WA') THEN 0 END,
   CASE WHEN st='CE' THEN '[]'::jsonb WHEN st='WA' THEN '[{"case_no":1,"status":"WA"}]'::jsonb END,'secret diagnostic'
 FROM (VALUES (1,'Pending',NULL,NULL::interval,NULL::interval),
  (2,'SE','vm2',NULL,interval '2d'),(3,'Pending',NULL,NULL,NULL),
  (4,'Judging','vm2',interval '-1 second',NULL),(5,'Judging','vm3',interval '2 minutes',NULL),
  (6,'SE','vm3',NULL,interval '2h'),(7,'CE','vm3',NULL,interval '1h'),
  (8,'WA','vm2',NULL,interval '1h'),(9,'Pending',NULL,NULL,NULL)) v(n,st,node,lease,age) ORDER BY n;
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,
   status,trigger_type,requested_at,triggered_by,rejudge_reason)
 VALUES(2,1,1,1000,128,1,100,'Pending','rejudge',now(),1,'private reason');
 INSERT INTO judge_jobs(run_id,dispatch_attempts) SELECT id,case when id=3 then 3 else 1 end from submission_judge_runs;`)
	h := (&classroomapi.Server{Monitor: monitor.New(db, cache, "vm2", "vm2,vm3"), DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("q"), 32)}).Handler()
	call := func(method, path, token, body string, want int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s: %d want %d", path, rr.Code, want)
		}
		if want != 200 {
			return nil
		}
		var e struct{ Data json.RawMessage }
		if err := json.Unmarshal(rr.Body.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if method == "GET" {
			if !strings.Contains(rr.Header().Get("Cache-Control"), "no-store") {
				t.Fatal("cacheable")
			}
			for _, word := range []string{"secret", "hidden", "private reason", "source_code", "case_results", "compile_output", "@test.invalid"} {
				if bytes.Contains(e.Data, []byte(word)) {
					t.Fatalf("leaked %s", word)
				}
			}
		}
		return e.Data
	}
	login := func(name string) string {
		data := call("POST", "auth/login", "", fmt.Sprintf(`{"login":%q,"password":"fixture-only"}`, name), 200)
		var tok struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(data, &tok) != nil || tok.Token == "" {
			t.Fatal("login")
		}
		return tok.Token
	}
	token := login("admin")
	const path = "admin/judge-queue"
	call("GET", path, "", "", 401)
	call("GET", path, login("teacher"), "", 403)
	call("POST", path, token, "", 405)
	for _, q := range []string{"filter=wa", "filter=se&filter=issues", "page=0", "page_size=999", "node=a&node=b", "q=%00"} {
		call("GET", path+"?"+q, token, "", 400)
	}
	type response struct {
		QueueAvailable bool     `json:"queue_available"`
		Configured     []string `json:"configured_nodes"`
		QueueLength    *int64   `json:"queue_length"`
		Snapshot       struct {
			Page, Total int
			Counts      struct{ Pending, Judging, Delayed, Expired, SE int }
			Items       []struct {
				ID     int `json:"run_id"`
				Issue  string
				Status string
			}
		}
	}
	check := func(q string, total int, ids ...int) response {
		t.Helper()
		data := call("GET", path+"?"+q, token, "", 200)
		var r response
		if json.Unmarshal(data, &r) != nil || r.Snapshot.Total != total || len(r.Snapshot.Items) != len(ids) {
			t.Fatalf("invalid %s %s", q, data)
		}
		for i, id := range ids {
			if r.Snapshot.Items[i].ID != id {
				t.Fatalf("wrong order: %s", data)
			}
		}
		return r
	}
	const stream = "eduoj:{judge}:runs"
	if err := cache.Set(ctx, stream, "unreadable", 0).Err(); err != nil {
		t.Fatal(err)
	}
	r := check("", 4, 4, 1, 3, 6)
	if strings.Join(r.Configured, ",") != "vm2,vm3" {
		t.Fatal("missing configured nodes")
	}
	if r.QueueAvailable || r.QueueLength != nil {
		t.Fatal("unavailable is not zero")
	}
	c := r.Snapshot.Counts
	if c.Pending != 4 || c.Judging != 2 || c.Delayed != 2 || c.Expired != 1 || c.SE != 1 {
		t.Fatalf("bad totals %+v", c)
	}
	if err := cache.Del(ctx, stream).Err(); err != nil {
		t.Fatal(err)
	}
	r = check("filter=pending&q=2", 1, 10)
	if !r.QueueAvailable || r.QueueLength == nil || *r.QueueLength != 0 || r.Snapshot.Items[0].Issue != "" {
		t.Fatal("fresh rejudge should not inherit submission age")
	}
	if err := cache.Do(ctx, "XADD", stream, "*", "run", "1").Err(); err != nil {
		t.Fatal(err)
	}
	r = check("filter=expired&node=vm2", 1, 4)
	if r.QueueLength == nil || *r.QueueLength != 1 {
		t.Fatal("wrong depth")
	}
	check("filter=se&node=vm3", 1, 6)
	check("filter=delayed&node=%40waiting", 2, 1, 3)
	check("filter=judging&node=vm3", 1, 5)
	check("q="+url.QueryEscape("算法")+"&page_size=2&page=9", 4, 3, 6)
	check("q=two%20sum&node=vm2", 1, 4)
	check("q=unknown", 0)
	if cache.XLen(ctx, stream).Val() != 1 {
		t.Fatal("inspection consumed a message")
	}
	must("UPDATE courses SET deleted_at=now() WHERE id=1")
	check("", 0)
	must("INSERT INTO account_password_resets(user_id) VALUES(1)")
	call("GET", path, token, "", 403)
}
