package classroomapi_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/storage"
)

func TestGlobalAuditBoundariesAtomicityAndTieBreakQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()

	const adminPass = "AuditQA-Admin-Secret-2026!"
	const userPass = "AuditQA-User-Secret-2026!"
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return adminPass, nil }); err != nil {
		t.Fatal(err)
	}
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}

	h := (&classroomapi.Server{
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("a"), 32),
		Files:      storage.Courseware{Directory: t.TempDir()},
	}).Handler()

	call := func(method, path, body, token string, cookie *http.Cookie, want int) (json.RawMessage, []*http.Cookie) {
		t.Helper()
		req := httptest.NewRequest(method, "https://192.168.3.210/api/v1"+path, strings.NewReader(body))
		req.RemoteAddr = "198.51.100.80:45300"
		req.TLS = &tls.ConnectionState{}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		res := rec.Result()
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d body=%s", method, path, res.StatusCode, want, rec.Body.String())
		}
		if want >= 400 || strings.HasSuffix(path, ".csv") {
			return nil, res.Cookies()
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
			t.Fatalf("%s %s: decode err: %v", method, path, err)
		}
		return env.Data, res.Cookies()
	}

	login := func(username, password string) (string, *http.Cookie) {
		t.Helper()
		data, cookies := call("POST", "/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, username, password), "", nil, 200)
		var out struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
			t.Fatalf("missing token for %s", username)
		}
		for _, c := range cookies {
			if c.Name == "__Host-eduoj_refresh" {
				return out.Token, c
			}
		}
		t.Fatal("missing refresh cookie")
		return "", nil
	}

	adminTok, _ := login(accounts.AdminName, adminPass)

	// 1. Transactional rollback on audit failure for auth.register -> no unaudited user persists.
	must("ALTER TABLE platform_events ADD CONSTRAINT qa_block_reg CHECK (action <> 'auth.register') NOT VALID")
	call("POST", "/auth/register", fmt.Sprintf(`{"username":"rolled_back","email":"rb@example.test","password":%q}`, userPass), "", nil, 503)
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE username='rolled_back')").Scan(&exists); err != nil || exists {
		t.Fatal("unaudited user registration must roll back")
	}
	must("ALTER TABLE platform_events DROP CONSTRAINT qa_block_reg")

	// Register teacher and student cleanly.
	call("POST", "/auth/register", fmt.Sprintf(`{"username":"qa_teacher","email":"qt@example.test","password":%q}`, userPass), "", nil, 201)
	call("POST", "/auth/register", fmt.Sprintf(`{"username":"qa_student","email":"qs@example.test","password":%q}`, userPass), "", nil, 201)
	var teacherID, studentID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='qa_teacher'").Scan(&teacherID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='qa_student'").Scan(&studentID); err != nil {
		t.Fatal(err)
	}
	teacherTok, _ := login("qa_teacher", userPass)
	studentTok, studentCookie := login("qa_student", userPass)

	// 2. Create public self-enroll course, verify course teacher gets 403 and non-GET methods get 405 on /admin/audit.
	call("POST", "/courses", `{"title":"审计公开课","slug":"audit-open","teacher":"qa_teacher","visibility":"public","enrollment_mode":"self"}`, adminTok, nil, 201)
	call("GET", "/admin/audit", "", teacherTok, nil, 403)
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		call(method, "/admin/audit", "", adminTok, nil, 405)
	}

	// 3. Transactional rollback for course.join; then normal join records once, duplicate join records zero extra.
	must("ALTER TABLE platform_events ADD CONSTRAINT qa_block_join CHECK (action <> 'course.join') NOT VALID")
	call("POST", "/courses/1/join", "", studentTok, nil, 503)
	var enrolled bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM course_members WHERE course_id=1 AND user_id=$1)", studentID).Scan(&enrolled); err != nil || enrolled {
		t.Fatal("unaudited course.join must roll back")
	}
	must("ALTER TABLE platform_events DROP CONSTRAINT qa_block_join")
	call("POST", "/courses/1/join", "", studentTok, nil, 200)
	call("POST", "/courses/1/join", "", studentTok, nil, 200)
	var joinEvents int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM platform_events WHERE action='course.join' AND actor_id=$1", studentID).Scan(&joinEvents); err != nil || joinEvents != 1 {
		t.Fatalf("expected 1 course.join event, got %d (err=%v)", joinEvents, err)
	}

	// 4. Student viewing own submission does NOT log submission.review; teacher exporting CSV logs grades.export.
	must(`INSERT INTO lessons(course_id,title,content_md,is_published,is_visible) VALUES(1,'L1','',true,true)`)
	must(`INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published,is_visible) VALUES(1,1,'E1','p',100,true,true)`)
	must(`INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial) VALUES(1,1,$1,'python3','print(1)',false)`, studentID)
	must(`INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status) VALUES(1,1,1,1000,128,1,100,'Pending')`)
	call("GET", "/submissions/1/runs", "", studentTok, nil, 200)
	var selfReviews int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM platform_events WHERE action='submission.review'").Scan(&selfReviews); err != nil || selfReviews != 0 {
		t.Fatalf("self submission view must not log submission.review, got %d", selfReviews)
	}
	call("GET", "/courses/1/gradebook.csv", "", teacherTok, nil, 200)
	var csvExports int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM platform_events WHERE action='grades.export' AND actor_id=$1", teacherID).Scan(&csvExports); err != nil || csvExports != 1 {
		t.Fatalf("expected 1 grades.export event, got %d", csvExports)
	}

	// 5. Logout NEVER stays active when audit write fails; session is still revoked.
	must("ALTER TABLE platform_events ADD CONSTRAINT qa_block_logout CHECK (action <> 'auth.logout') NOT VALID")
	call("POST", "/auth/logout", "", "", studentCookie, 200)
	call("GET", "/me", studentTok, "", nil, 401)
	must("ALTER TABLE platform_events DROP CONSTRAINT qa_block_logout")

	// 6. Reading /admin/audit MUST NOT create audit recursion (count remains identical across repeated reads).
	type auditResp struct {
		Total int `json:"total"`
		Page  int `json:"page"`
		Items []struct {
			Source  string `json:"source"`
			EventID int64  `json:"event_id"`
			Action  string `json:"action"`
		} `json:"items"`
	}
	readAudit := func(qs string) auditResp {
		t.Helper()
		raw, _ := call("GET", "/admin/audit?"+qs, "", adminTok, nil, 200)
		var r auditResp
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	before := readAudit("page=1")
	after := readAudit("page=1")
	if before.Total != after.Total {
		t.Fatalf("audit query must not self-log: before=%d after=%d", before.Total, after.Total)
	}

	// 7. UTC+8 exact date boundary & identical-timestamp multi-source tie-breaking (source ASC, event_id DESC).
	must(`INSERT INTO platform_events(occurred_at,actor_id,action,target_type,target_id) VALUES
	 ('2026-06-15T23:59:59+08:00',1,'account.profile','user',1),
	 ('2026-06-16T00:00:00+08:00',1,'account.profile','user',1),
	 ('2026-06-16T00:00:00+08:00',1,'account.password','user',1);`)
	must(`INSERT INTO courseware_assets(course_id,uploader_id,original_filename,storage_key,content_type,size_bytes,sha256,created_at) VALUES
	 (1,$1,'a.docx','k1','docx',10,'s1','2026-06-16T00:00:00+08:00')`, teacherID)
	must(`INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json,created_at) VALUES
	 (1,1,2,'course.settings','course',1,'{}'::jsonb,'2026-06-16T00:00:00+08:00')`)

	day15 := readAudit("from=2026-06-15&to=2026-06-15")
	if day15.Total != 1 || day15.Items[0].Action != "account.profile" {
		t.Fatalf("expected 1 event on UTC+8 2026-06-15, got %+v", day15)
	}
	// On 2026-06-16 00:00:00+08 there are 4 events with identical timestamp across 3 sources:
	// source ASC: asset -> course -> platform (with higher event_id first: account.password before account.profile).
	p1 := readAudit("from=2026-06-16&to=2026-06-16&page=1&page_size=2")
	p2 := readAudit("from=2026-06-16&to=2026-06-16&page=2&page_size=2")
	if p1.Total != 4 || p2.Total != 4 || len(p1.Items) != 2 || len(p2.Items) != 2 {
		t.Fatalf("unexpected tie-break pagination: p1=%+v p2=%+v", p1, p2)
	}
	gotOrder := []string{
		p1.Items[0].Source + ":" + p1.Items[0].Action,
		p1.Items[1].Source + ":" + p1.Items[1].Action,
		p2.Items[0].Source + ":" + p2.Items[0].Action,
		p2.Items[1].Source + ":" + p2.Items[1].Action,
	}
	wantOrder := []string{"asset:asset.upload", "course:course.settings", "platform:account.password", "platform:account.profile"}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("tie-break order mismatch: got=%v want=%v", gotOrder, wantOrder)
	}
}
