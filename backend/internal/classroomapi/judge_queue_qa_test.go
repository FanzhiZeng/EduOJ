package classroomapi_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/monitor"
	"eduoj.local/backend/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

func TestJudgeQueueBoundariesDeduplicationAndTimingQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()

	const adminPass = "P3QA-Admin-Secret-2026!"
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return adminPass, nil }); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("P3QA-Student-Secret-2026!"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users(username,email,display_name,password_hash,global_role) VALUES('stu_q','stuq@example.test','学生',$1,'user')`, string(hash))
	must(`INSERT INTO courses(slug,title,created_by) VALUES('ds','数据结构',1);
	 INSERT INTO lessons(course_id,title,content_md) VALUES(1,'L1','');
	 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score) VALUES(1,1,'快速排序','prompt',100);`)

	// Create 6 submissions to test exact threshold boundaries & non-duplication:
	// sub 1: Pending 55s with dispatch_attempts=2 -> NOT delayed (pending only).
	// sub 2: Pending 75s AND dispatch_attempts=4 -> counted ONCE as delayed (no double counting).
	// sub 3: Judging with lease_expires_at in future (+30s) -> judging only, NOT expired.
	// sub 4: Multiple runs on same submission:
	//   - run 4: SE finished 23h50m ago (in 24h window -> counted as SE)
	//   - run 5: SE finished 24h10m ago (outside 24h window -> excluded)
	//   - run 6: TLE finished 5m ago (student verdict -> excluded)
	//   - run 7: AC finished 2m ago (student verdict -> excluded)
	//   - run 8: fresh rejudge Pending requested_at=now(), missing judge_jobs row -> dispatch_attempts=null, NOT delayed.
	// sub 5: SE finished 10m ago (newer than run 4 -> must sort BEFORE run 4 in SE list).
	// sub 6: Judging with lease_expires_at 10s ago -> expired (must sort BEFORE delayed & se).
	must(`INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial,created_at) VALUES
	 (1,1,2,'python3','code1',false,now()-interval '55 seconds'),
	 (1,1,2,'python3','code2',false,now()-interval '75 seconds'),
	 (1,1,2,'python3','code3',false,now()-interval '10 seconds'),
	 (1,1,2,'python3','code4',false,now()-interval '2 days'),
	 (1,1,2,'python3','code5',false,now()-interval '15 minutes'),
	 (1,1,2,'python3','code6',false,now()-interval '2 minutes');`)

	must(`INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,
	  status,trigger_type,triggered_by,claimed_by,requested_at,lease_expires_at,finished_at,score,case_results_json) VALUES
	 (1,1,1,1000,128,1,100,'Pending','submit',NULL,NULL,NULL,NULL,NULL,NULL,NULL),
	 (2,1,1,1000,128,1,100,'Pending','submit',NULL,NULL,NULL,NULL,NULL,NULL,NULL),
	 (3,1,1,1000,128,1,100,'Judging','submit',NULL,'vm2',NULL,now()+interval '30 seconds',NULL,NULL,NULL),
	 (4,1,1,1000,128,1,100,'SE','submit',NULL,'vm2',NULL,NULL,now()-interval '23 hours 50 minutes',NULL,NULL),
	 (4,1,1,1000,128,1,100,'SE','submit',NULL,'vm2',NULL,NULL,now()-interval '24 hours 10 minutes',NULL,NULL),
	 (4,1,1,1000,128,1,100,'TLE','submit',NULL,'vm3',NULL,NULL,now()-interval '5 minutes',0,'[{"case_no":1,"status":"TLE"}]'::jsonb),
	 (4,1,1,1000,128,1,100,'AC','rejudge',1,'vm3',now()-interval '3 minutes',NULL,now()-interval '2 minutes',100,'[{"case_no":1,"status":"AC"}]'::jsonb),
	 (4,1,1,1000,128,1,100,'Pending','rejudge',1,NULL,now(),NULL,NULL,NULL,NULL),
	 (5,1,1,1000,128,1,100,'SE','submit',NULL,'vm3',NULL,NULL,now()-interval '10 minutes',NULL,NULL),
	 (6,1,1,1000,128,1,100,'Judging','submit',NULL,'vm2',NULL,now()-interval '10 seconds',NULL,NULL,NULL);`)

	// Add judge_jobs for all runs EXCEPT run 8 (to verify LEFT JOIN NULL dispatch_attempts).
	must(`INSERT INTO judge_jobs(run_id,dispatch_attempts) VALUES (1,2),(2,4),(3,1),(4,1),(5,1),(6,1),(7,1),(9,1),(10,2);`)

	h := (&classroomapi.Server{
		Monitor:    monitor.New(db, cache, "vm2", "vm2,vm3"),
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("j"), 32),
		Files:      storage.Courseware{Directory: t.TempDir()},
	}).Handler()

	call := func(token, method, path, body string, want int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, strings.NewReader(body))
		req.RemoteAddr = "198.51.100.70:45200"
		req.TLS = &tls.ConnectionState{}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d want %d body=%s", method, path, rec.Code, want, rec.Body.String())
		}
		if want != 200 {
			return nil
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data
	}

	loginData := call("", "POST", "/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, accounts.AdminName, adminPass), 200)
	var tok struct {
		Token string `json:"access_token"`
	}
	_ = json.Unmarshal(loginData, &tok)

	// 1. Validation boundaries: 160 CJK allowed, 161 rejected; >255B node rejected; NUL in node rejected.
	call(tok.Token, "GET", "/admin/judge-queue?q="+url.QueryEscape(strings.Repeat("排", 160)), "", 200)
	call(tok.Token, "GET", "/admin/judge-queue?q="+url.QueryEscape(strings.Repeat("排", 161)), "", 400)
	call(tok.Token, "GET", "/admin/judge-queue?node="+strings.Repeat("n", 256), "", 400)
	call(tok.Token, "GET", "/admin/judge-queue?node=vm2%00x", "", 400)

	type queueResp struct {
		Snapshot struct {
			Page   int `json:"page"`
			Total  int `json:"total"`
			Counts struct {
				Pending int `json:"pending"`
				Judging int `json:"judging"`
				Delayed int `json:"delayed"`
				Expired int `json:"expired"`
				SE      int `json:"se"`
			} `json:"counts"`
			Items []struct {
				RunID            int    `json:"run_id"`
				Issue            string `json:"issue"`
				DispatchAttempts *int   `json:"dispatch_attempts"`
			} `json:"items"`
		} `json:"snapshot"`
	}

	// 2. Verify counts & exact priority order: expired(10) -> delayed(2) -> newest SE(9) -> older SE(4).
	// Pending(1) at 55s/2 attempts and fresh rejudge Pending(8) are NOT delayed; TLE(6)/AC(7)/old SE(5) excluded.
	raw := call(tok.Token, "GET", "/admin/judge-queue?filter=issues", "", 200)
	var resp queueResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	c := resp.Snapshot.Counts
	if c.Pending != 3 || c.Judging != 2 || c.Delayed != 1 || c.Expired != 1 || c.SE != 2 {
		t.Fatalf("unexpected counts (want pending=3 judging=2 delayed=1 expired=1 se=2): %+v", c)
	}
	wantIDs := []int{10, 2, 9, 4}
	if resp.Snapshot.Total != 4 || len(resp.Snapshot.Items) != 4 {
		t.Fatalf("expected 4 issues, got %s", string(raw))
	}
	for i, wantID := range wantIDs {
		if resp.Snapshot.Items[i].RunID != wantID {
			t.Fatalf("wrong issue ordering at %d: got run_id=%d want %d (full=%s)", i, resp.Snapshot.Items[i].RunID, wantID, string(raw))
		}
	}

	// 3. Out-of-bounds page clamps cleanly to last valid page.
	clampedRaw := call(tok.Token, "GET", "/admin/judge-queue?filter=issues&page_size=2&page=99", "", 200)
	var clamped queueResp
	_ = json.Unmarshal(clampedRaw, &clamped)
	if clamped.Snapshot.Page != 2 || clamped.Snapshot.Total != 4 || len(clamped.Snapshot.Items) != 2 ||
		clamped.Snapshot.Items[0].RunID != 9 || clamped.Snapshot.Items[1].RunID != 4 {
		t.Fatalf("unexpected clamped page 2: %s", string(clampedRaw))
	}

	// 4. Fresh rejudge without judge_jobs row returns dispatch_attempts=null without error and is not delayed.
	sub4Pending := call(tok.Token, "GET", "/admin/judge-queue?filter=pending&q=4", "", 200)
	var pResp queueResp
	_ = json.Unmarshal(sub4Pending, &pResp)
	if pResp.Snapshot.Total != 1 || pResp.Snapshot.Items[0].RunID != 8 || pResp.Snapshot.Items[0].Issue != "" || pResp.Snapshot.Items[0].DispatchAttempts != nil {
		t.Fatalf("unexpected fresh rejudge without judge_jobs: %s", string(sub4Pending))
	}
}
