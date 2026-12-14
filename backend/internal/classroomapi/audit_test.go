package classroomapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"eduoj.local/backend/internal/accounts"
	"eduoj.local/backend/internal/classroomapi"
)

func TestGlobalAuditLifecycleAndPrivacy(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	ctx := context.Background()
	const pass = "private-test-credential-only"
	const name = "lab_user"
	if _, err := accounts.EnsureAdmin(ctx, db, func() (string, error) { return pass, nil }); err != nil {
		t.Fatal(err)
	}
	h := (&classroomapi.Server{DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("x"), 32)}).Handler()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	call := func(method, path, body, token string, want int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s got %d, want %d", method, path, rr.Code, want)
		}
		if want >= 400 {
			return nil
		}
		var response struct{ Data json.RawMessage }
		if json.Unmarshal(rr.Body.Bytes(), &response) != nil {
			t.Fatal("invalid response")
		}
		if strings.HasPrefix(path, "admin/audit") {
			if rr.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable")
			}
			for _, secret := range []string{pass, "@test.invalid", "fake_secret", "PRIVATE1", "meta_json", "password_hash", "password_version", "access_token", "source_code", "invalid-name", "wrong-secret", "private display", "$2a$"} {
				if strings.Contains(rr.Body.String(), secret) {
					t.Fatalf("audit leaked %s", secret)
				}
			}
		}
		return response.Data
	}
	login := func(who string) string {
		t.Helper()
		d := call("POST", "auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, who, pass), "", 200)
		var tok struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(d, &tok) != nil || tok.Token == "" {
			t.Fatal("no token")
		}
		return tok.Token
	}
	admin := login(accounts.AdminName)
	call("POST", "auth/register", fmt.Sprintf(`{"username":"lab_user","email":"user@test.invalid","password":%q}`, pass), "", 201)
	user := login(name)
	call("GET", "admin/audit", "", "", 401)
	call("GET", "admin/audit", "", user, 403)
	call("DELETE", "admin/audit", "", admin, 405)
	call("POST", "auth/login", `{"login":"invalid-name","password":"wrong-secret"}`, "", 401)
	call("POST", "auth/login", `{"login":"lab_user","password":"wrong-secret"}`, "", 401)
	call("PATCH", "me", `{"display_name":"private display"}`, user, 200)
	call("PATCH", "me", `{"display_name":"private display"}`, user, 200)
	call("POST", "me/password", fmt.Sprintf(`{"current_password":%q,"new_password":"new-private-test-password"}`, pass), user, 200)
	var uid, cid int64
	if err := db.QueryRow("SELECT id FROM users WHERE username=$1", name).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("admin/users/%d", uid)
	call("PATCH", path, `{"is_active":false}`, admin, 200)
	call("PATCH", path, `{"is_active":false}`, admin, 200)
	call("PATCH", path, `{"is_active":true}`, admin, 200)
	must("ALTER TABLE platform_events ADD CONSTRAINT reject_test CHECK (action <> 'account.disable') NOT VALID")
	call("PATCH", path, `{"is_active":false}`, admin, 503)
	var active bool
	if err := db.QueryRow("SELECT is_active FROM users WHERE id=$1", uid).Scan(&active); err != nil || !active {
		t.Fatal("unaudited account change committed")
	}
	if err := db.QueryRow(`INSERT INTO courses(title,slug,created_by,join_code,enrollment_mode) SELECT '审计测试','audit',id,'PRIVATE1','invite' FROM users WHERE username=$1 RETURNING id`, accounts.AdminName).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json)
 SELECT id,$1,1,'member.change','user',$2,'{"before":"student","after":"ta","reason":"fake_secret"}'::jsonb FROM users WHERE username=$3`, cid, uid, accounts.AdminName)
	must("INSERT INTO account_password_resets(user_id) SELECT id FROM users WHERE username=$1", accounts.AdminName)
	call("GET", "admin/audit", "", admin, 403)
	must("UPDATE account_password_resets SET ended_at=now() WHERE ended_at IS NULL")
	type item struct {
		Source, Action, Outcome string
		ID                      int64 `json:"event_id"`
		Actor, Target           *string
		Before                  string `json:"previous_role"`
		After                   string `json:"new_role"`
	}
	type report struct {
		Total, Page int
		Items       []item
		Since       time.Time `json:"started_at"`
		Anchor      time.Time `json:"as_of"`
	}
	read := func(q string) report {
		t.Helper()
		d := call("GET", "admin/audit?"+q, "", admin, 200)
		var v report
		if json.Unmarshal(d, &v) != nil || v.Since.IsZero() || v.Anchor.IsZero() || v.Items == nil {
			t.Fatalf("invalid audit response: %s", d)
		}
		return v
	}
	// Exercise the remaining pre-existing sources with deliberately sensitive content.
	must(`INSERT INTO courseware_assets(course_id,uploader_id,original_filename,storage_key,content_type,size_bytes,sha256)
          VALUES ($1,$2,'fake_secret','fake_secret','docx',123,'fake_secret')`, cid, uid)
	must(`INSERT INTO lessons(course_id,title,content_md) VALUES(1,'lesson','fake_secret');
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score) VALUES(1,1,'add','fake_secret',100);
 INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES(1,1000,128);
 INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path)
 VALUES(1,1,1,'fake_secret.in','fake_secret.out');
 INSERT INTO testcase_visibility_changes(testcase_id,actor_id,is_public) VALUES(1,1,true);
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial)
 VALUES(1,1,2,'python3','fake_secret',false);
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,trigger_type,triggered_by,rejudge_reason,requested_at)
 VALUES(1,1,1,1000,128,1,100,'rejudge',1,'fake_secret',now())`)
	// Only the authorized review is logged. Its contents stay out of the feed.
	call("GET", "submissions/1/runs", "", admin, 200)
	all := read("")
	events := map[string]int{}
	for _, name := range []string{"asset.upload", "judge.rejudge", "testcase.show", "submission.review"} {
		found := false
		for _, row := range all.Items {
			if row.Action == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing source %s", name)
		}
	}
	for _, row := range all.Items {
		events[row.Action]++
		if row.Action == "auth.rejected" && (row.Actor != nil || row.Outcome != "failure") {
			t.Fatal("false attribution")
		}
	}
	for action, n := range map[string]int{"auth.login": 2, "auth.rejected": 2, "account.profile": 1, "account.password": 1, "auth.register": 1, "account.recover": 1, "account.enable": 1, "account.disable": 1, "member.change": 1} {
		if events[action] != n {
			t.Fatalf("%s: %+v", action, events)
		}
	}
	filtered := read("group=course&q=" + url.QueryEscape("审计测试"))
	if filtered.Total != 1 || filtered.Items[0].Before != "student" || filtered.Items[0].After != "ta" {
		t.Fatal("lost safe role transition")
	}
	if read("result=failure").Total != 2 || read("result=failure&q=LAB_USER").Total != 1 {
		t.Fatal("failure filter")
	}
	if read("from=2001-01-01&to=2001-01-01").Total != 0 {
		t.Fatal("date filter")
	}
	must("INSERT INTO platform_events(action,target_type) VALUES('auth.rejected','user')")
	fixed := read("page=999&page_size=1&as_of=" + url.QueryEscape(all.Anchor.Format(time.RFC3339Nano)))
	if fixed.Total != all.Total || fixed.Page != all.Total || len(fixed.Items) != 1 || read("").Total != all.Total+1 {
		t.Fatal("unstable snapshot")
	}
	for _, bad := range []string{"page=0", "group=all", "page_size=51", "to=bad", "from=2026-01-02&to=2026-01-01", "q=%00", "result=bad", "group=auth&group=course", "as_of=nope"} {
		call("GET", "admin/audit?"+bad, "", admin, 400)
	}
}
