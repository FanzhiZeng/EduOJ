package classroomapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eduoj.local/backend/internal/checker"
	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/judge"
	"golang.org/x/crypto/bcrypt"
)

func TestCheckerBuildSlotAuthConcurrencyVersionPinAndUnavailableQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("checker-qa-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO users(username,email,display_name,password_hash,global_role,is_active) VALUES
		('chk_admin','chk_admin@test.invalid','Chk Admin',$1,'admin',true),
		('chk_author','chk_author@test.invalid','Chk Author',$1,'user',true),
		('chk_teacher','chk_teacher@test.invalid','Chk Teacher',$1,'user',true),
		('chk_student','chk_student@test.invalid','Chk Student',$1,'user',true),
		('chk_mustchg','chk_mustchg@test.invalid','Chk MustChg',$1,'user',true)`, string(hash))
	must(`INSERT INTO courses(slug,title,created_by,status,learning_open) VALUES('chk-c1','Checker 课程',3,'published',true);
		INSERT INTO course_members VALUES(1,3,'teacher'),(1,4,'student');
		INSERT INTO lessons(course_id,title,content_md,is_visible,asset_visible) VALUES(1,'课时一','正文',true,true)`)

	root := t.TempDir()
	h := (&classroomapi.Server{
		DB:            db,
		Cache:         cache,
		SigningKey:    bytes.Repeat([]byte("c"), 32),
		CaseDirectory: root,
	}).Handler()

	rawCall := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		zipBody := false
		switch v := body.(type) {
		case nil:
		case []byte:
			raw = v
			zipBody = true
		default:
			raw, _ = json.Marshal(v)
		}
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, bytes.NewReader(raw))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if zipBody {
			req.Header.Set("Content-Type", "application/zip")
		} else if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		rr := rawCall(method, path, token, body)
		if rr.Code != want {
			t.Fatalf("%s %s got %d want %d body=%s", method, path, rr.Code, want, rr.Body.String())
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatalf("%s %s invalid json: %v", method, path, err)
		}
		return env.Data
	}
	login := func(name, pass string) string {
		data := call("POST", "auth/login", "", map[string]string{"login": name, "password": pass}, 200)
		var out struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(data, &out) != nil || out.Token == "" {
			t.Fatalf("login %s failed", name)
		}
		return out.Token
	}
	makeZip := func(in, out string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for k, v := range map[string]string{"1.in": in, "1.out": out} {
			f, err := zw.Create(k)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(f, v)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	adminTok := login("chk_admin", "checker-qa-pass")
	authorTok := login("chk_author", "checker-qa-pass")
	teacherTok := login("chk_teacher", "checker-qa-pass")
	studentTok := login("chk_student", "checker-qa-pass")

	// Forced-password-change user cannot access checker endpoints.
	var resetOut struct {
		Temp string `json:"temporary_password"`
	}
	if err := json.Unmarshal(call("POST", "admin/users/5/reset-password", adminTok, map[string]any{"current_password": "checker-qa-pass", "password_version": 1}, 200), &resetOut); err != nil {
		t.Fatal(err)
	}
	mustChgTok := login("chk_mustchg", resetOut.Temp)

	// 1. Auth & validation boundaries.
	call("GET", "checker/template", "", nil, 401)
	call("POST", "checker/builds", "", map[string]string{"code": "int main(){}"}, 401)
	call("GET", "checker/builds/1", "", nil, 401)
	call("GET", "checker/template", mustChgTok, nil, 403)
	call("POST", "checker/builds", mustChgTok, map[string]string{"code": "int main(){}"}, 403)

	call("POST", "checker/builds", authorTok, map[string]string{"code": "   "}, 400)
	call("POST", "checker/builds", authorTok, map[string]string{"code": "int main(){}\x00"}, 400)
	call("POST", "checker/builds", authorTok, map[string]string{"code": strings.Repeat("a", 65537)}, 400)

	// 2. Build slot isolation, 409 busy guard, >90s abandonment replacement, and expired lease reclaim.
	const customC1 = "// SECRET_CHECKER_C1\nint main(){return 0;}"
	const customC2 = "// SECRET_CHECKER_C2\nint main(){return 0;}"
	const uncompiledC3 = "// SECRET_CHECKER_C3\nint main(){return 0;}"

	var tpl struct {
		Code      string
		Templates []checker.Template
	}
	if err := json.Unmarshal(call("GET", "checker/template", authorTok, nil, 200), &tpl); err != nil || tpl.Code != checker.Default || len(tpl.Templates) != 5 || tpl.Templates[0].Code != tpl.Code {
		t.Fatalf("missing template catalog %v", err)
	}
	var b1 struct{ ID int64 }
	if err := json.Unmarshal(call("POST", "checker/builds", authorTok, map[string]string{"code": customC1}, 202), &b1); err != nil {
		t.Fatal(err)
	}
	// Second concurrent build from same user while Pending must return 409.
	call("POST", "checker/builds", authorTok, map[string]string{"code": customC2}, 409)
	// Even platform admin cannot read another user's checker build status.
	call("GET", fmt.Sprintf("checker/builds/%d", b1.ID), adminTok, nil, 404)
	call("GET", fmt.Sprintf("checker/builds/%d", b1.ID), teacherTok, nil, 404)

	// Verify BuildOne handling when local go-judge returns HTTP 503 (errSandboxUnavailable):
	// it must return an error for worker backoff and must NOT permanently mark the build SE with code=NULL.
	downSandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	downWorker := judge.Worker{
		DB:       db,
		Sandbox:  judge.Sandbox{URL: downSandbox.URL + "/run", Client: downSandbox.Client()},
		Checkers: &judge.CheckerCache{},
	}
	worked, buildErr := downWorker.BuildOne(context.Background())
	downSandbox.Close()
	if !worked {
		t.Fatal("expected BuildOne to claim pending build")
	}
	var statusAfterDown string
	var codeNullAfterDown bool
	if err := db.QueryRow("SELECT status, code IS NULL FROM checker_builds WHERE id=$1", b1.ID).Scan(&statusAfterDown, &codeNullAfterDown); err != nil {
		t.Fatal(err)
	}
	if buildErr == nil || statusAfterDown == "SE" || codeNullAfterDown {
		t.Errorf("BuildOne on 503 sandbox availability error burned build to status=%q code_null=%v err=%v; want error returned and build preserved for peer takeover", statusAfterDown, codeNullAfterDown, buildErr)
	}

	// Reclaim directly, without a test-side rewrite of the failed task.
	if statusAfterDown != "Pending" {
		t.Fatalf("expected immediate requeue, got %s", statusAfterDown)
	}
	okSandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(200)
			return
		}
		fmt.Fprint(w, `[{"status":"Accepted","fileIds":{"main":"ok1"}}]`)
	}))
	defer okSandbox.Close()
	okWorker := judge.Worker{
		DB:       db,
		Sandbox:  judge.Sandbox{URL: okSandbox.URL + "/run", Client: okSandbox.Client()},
		Checkers: &judge.CheckerCache{},
	}
	if ok, err := okWorker.BuildOne(context.Background()); !ok || err != nil {
		t.Fatalf("peer reclaim BuildOne failed: ok=%v err=%v", ok, err)
	}
	var st string
	var attempt int
	var codeCleared bool
	if err := db.QueryRow("SELECT status,attempt,code IS NULL FROM checker_builds WHERE id=$1", b1.ID).Scan(&st, &attempt, &codeCleared); err != nil || st != "OK" || attempt != 2 || !codeCleared {
		t.Fatalf("expected reclaimed build OK attempt=2 code=NULL, got status=%s attempt=%d cleared=%v (%v)", st, attempt, codeCleared, err)
	}

	// Simulate expired Compiling lease -> healthy peer worker reclaims and finishes build, clearing code=NULL.
	must("UPDATE checker_builds SET status='Compiling',code=$2,lease_until=now()-interval '5 seconds',created_at=now(),attempt=1 WHERE id=$1", b1.ID, customC1)
	if ok, err := okWorker.BuildOne(context.Background()); !ok || err != nil {
		t.Fatalf("expired lease takeover: %v %v", ok, err)
	}
	if err := db.QueryRow("SELECT status,attempt,code IS NULL FROM checker_builds WHERE id=$1", b1.ID).Scan(&st, &attempt, &codeCleared); err != nil || st != "OK" || attempt != 2 || !codeCleared {
		t.Fatalf("lease recovery: %s %d %v %v", st, attempt, codeCleared, err)
	}
	// Late queued builds show a wait message. Never expire a live lease.
	route := fmt.Sprintf("checker/builds/%d", b1.ID)
	must("UPDATE checker_builds SET status='Pending',code=$2,created_at=now()-interval '20 seconds' WHERE id=$1", b1.ID, customC1)
	var delayed struct{ Delayed bool }
	if err := json.Unmarshal(call("GET", route, authorTok, nil, 200), &delayed); err != nil || !delayed.Delayed {
		t.Fatal("missing queue delay warning", err)
	}
	must("UPDATE checker_builds SET status='Compiling',created_at=now()-interval '95 seconds',lease_until=now()+interval '30 seconds' WHERE id=$1", b1.ID)
	if ok, err := okWorker.BuildOne(context.Background()); ok || err != nil {
		t.Fatalf("live build stolen: %v %v", ok, err)
	}
	if !bytes.Contains(call("GET", route, authorTok, nil, 200), []byte("Compiling")) {
		t.Fatal("live compiler reported as expired")
	}
	must("UPDATE checker_builds SET lease_until=now()-interval '1 second' WHERE id=$1", b1.ID)
	if !bytes.Contains(call("GET", route, authorTok, nil, 200), []byte("未及时响应")) {
		t.Fatal("expired task still shown as running")
	}
	if ok, err := okWorker.BuildOne(context.Background()); ok || err != nil {
		t.Fatalf("expired task retried: %v %v", ok, err)
	}
	if err := db.QueryRow("SELECT status,code IS NULL FROM checker_builds WHERE id=$1", b1.ID).Scan(&st, &codeCleared); err != nil || st != "SE" || !codeCleared {
		t.Fatal("abandoned source not cleared", err)
	}
	// Simulate abandoned >90s Pending build -> replacement gets a brand new ID and old ID returns 404.
	must("UPDATE checker_builds SET status='Pending',code=$2,created_at=now()-interval '95 seconds' WHERE id=$1", b1.ID, customC1)
	var b2 struct{ ID int64 }
	if err := json.Unmarshal(call("POST", "checker/builds", authorTok, map[string]string{"code": customC1}, 202), &b2); err != nil {
		t.Fatal(err)
	}
	if b2.ID == b1.ID {
		t.Fatalf("replacement build reused old id %d", b1.ID)
	}
	call("GET", fmt.Sprintf("checker/builds/%d", b1.ID), authorTok, nil, 404)
	if ok, err := okWorker.BuildOne(context.Background()); !ok || err != nil {
		t.Fatalf("build b2 failed: ok=%v err=%v", ok, err)
	}

	// 3. Save bank problem with customC1, reject uncompiledC3, verify secrecy and omitted checker_code preservation.
	draft := map[string]any{
		"title": "多解构造题", "prompt_md": "输出合法解", "max_score": 100,
		"time_limit_ms": 1000, "memory_limit_mb": 256,
		"languages": []string{"python3"}, "starter_codes": map[string]string{"python3": "# starter"},
		"samples": []map[string]string{{"input": "10", "output": "3 7"}}, "checker_code": uncompiledC3,
	}
	call("POST", "bank/programs", authorTok, draft, 409)

	draft["checker_code"] = customC1
	var prog struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(call("POST", "bank/programs", authorTok, draft, 201), &prog); err != nil {
		t.Fatal(err)
	}
	call("POST", fmt.Sprintf("exercises/%d/testcases?version=1", prog.ID), authorTok, makeZip("10", "3 7"), 201)
	call("POST", fmt.Sprintf("bank/%d/grants", prog.ID), authorTok, map[string]any{"username": "chk_teacher", "allow": true}, 200)

	// Author compiles customC2 (overwriting author's single build slot), yet editing title with existing customC1 OR omitted checker_code must still succeed.
	call("POST", "checker/builds", authorTok, map[string]string{"code": customC2}, 202)
	if ok, err := okWorker.BuildOne(context.Background()); !ok || err != nil {
		t.Fatalf("build customC2 failed: %v", err)
	}
	editKeep := map[string]any{
		"title": "多解构造题改名", "prompt_md": "输出合法解", "max_score": 100,
		"time_limit_ms": 1000, "memory_limit_mb": 256,
		"languages": []string{"python3"}, "starter_codes": map[string]string{"python3": "# starter"},
		"samples":  []map[string]string{{"input": "10", "output": "3 7"}},
		"revision": 1, "template_version": 1,
	}
	// Omitting checker_code must keep customC1.
	call("PUT", fmt.Sprintf("bank/%d/program", prog.ID), authorTok, editKeep, 200)
	var pinnedCode string
	if err := db.QueryRow("SELECT s.code FROM oj_problems p JOIN checker_sources s ON s.id=p.checker_id WHERE p.exercise_id=$1", prog.ID).Scan(&pinnedCode); err != nil || pinnedCode != customC1 {
		t.Fatalf("omitting checker_code reset custom checker: got %q (%v)", pinnedCode, err)
	}
	// Resending unchanged customC1 after slot was overwritten by customC2 must still succeed.
	editKeep["revision"] = 2
	editKeep["checker_code"] = customC1
	call("PUT", fmt.Sprintf("bank/%d/program", prog.ID), authorTok, editKeep, 200)

	// 4. Link to course 1 and verify checker source never leaks to granted user, course DTO (staff/student), testcases, or audit.
	var link struct{ ID int64 }
	if err := json.Unmarshal(call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": prog.ID, "lesson_id": 1, "bank_revision": 4, "course_revision": 1,
	}, 201), &link); err != nil {
		t.Fatal(err)
	}
	call("PATCH", fmt.Sprintf("exercises/%d/visibility", link.ID), teacherTok, map[string]any{"is_visible": true, "course_revision": 2}, 200)

	for name, raw := range map[string]json.RawMessage{
		"granted bank detail": call("GET", fmt.Sprintf("bank/%d", prog.ID), teacherTok, nil, 200),
		"course as teacher":   call("GET", "courses/1", teacherTok, nil, 200),
		"course as student":   call("GET", "courses/1", studentTok, nil, 200),
		"linked testcases":    call("GET", fmt.Sprintf("exercises/%d/testcases", link.ID), teacherTok, nil, 200),
		"admin audit":         call("GET", "admin/audit?page_size=50", adminTok, nil, 200),
	} {
		if bytes.Contains(raw, []byte("SECRET_CHECKER_C1")) || bytes.Contains(raw, []byte(`"checker_code"`)) {
			t.Fatalf("%s leaked checker source: %s", name, raw)
		}
	}

	// 5. Pin check across bank upgrade & course upgrade: course keeps C1 until explicit upgrade, then rejudge uses C2.
	var sub1 struct {
		SubmissionID int64 `json:"submission_id"`
		RunID        int64 `json:"run_id"`
	}
	if err := json.Unmarshal(call("POST", fmt.Sprintf("exercises/%d/submissions", link.ID), studentTok, map[string]any{
		"language": "python3", "source_code": "print(4, 6)", "template_version": 1,
	}, 201), &sub1); err != nil {
		t.Fatal(err)
	}
	// Mark run 1 finished so rejudge can queue run 2 later.
	must(`UPDATE submission_judge_runs SET status='AC',score=100,case_results_json='[{"case_no":1,"status":"AC","time_ms":1,"memory_kb":1}]',finished_at=now() WHERE id=$1`, sub1.RunID)
	must("UPDATE judge_jobs SET dispatch_status='done' WHERE run_id=$1", sub1.RunID)

	editKeep["revision"] = 3
	editKeep["checker_code"] = customC2
	call("PUT", fmt.Sprintf("bank/%d/program", prog.ID), authorTok, editKeep, 200)
	// Course 1 still pinned to C1.
	var courseCheckerBefore string
	if err := db.QueryRow("SELECT s.code FROM oj_problems p JOIN checker_sources s ON s.id=p.checker_id WHERE p.exercise_id=$1", link.ID).Scan(&courseCheckerBefore); err != nil || courseCheckerBefore != customC1 {
		t.Fatalf("implicit checker upgrade on course: got %q (%v)", courseCheckerBefore, err)
	}
	// Explicit upgrade switches course 1 to C2; rejudge pins C2 while run 1 stays pinned to C1.
	call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": prog.ID, "lesson_id": 1, "bank_revision": 5, "course_revision": 3, "exercise_id": link.ID,
	}, 201)
	call("POST", fmt.Sprintf("submissions/%d/rejudge", sub1.SubmissionID), teacherTok, map[string]string{"reason": "new checker"}, 202)
	var run1Code, run2Code string
	if err := db.QueryRow("SELECT s.code FROM submission_judge_runs r JOIN checker_sources s ON s.id=r.checker_id WHERE r.id=$1", sub1.RunID).Scan(&run1Code); err != nil || run1Code != customC1 {
		t.Fatalf("run 1 checker changed: %q (%v)", run1Code, err)
	}
	if err := db.QueryRow("SELECT s.code FROM submission_judge_runs r JOIN checker_sources s ON s.id=r.checker_id WHERE r.submission_id=$1 AND r.id>$2", sub1.SubmissionID, sub1.RunID).Scan(&run2Code); err != nil || run2Code != customC2 {
		t.Fatalf("rejudge run did not pin upgraded checker C2: %q (%v)", run2Code, err)
	}

	// Restoring checker.Default never requires compiling checker.Default in checker_builds.
	editKeep["revision"] = 4
	editKeep["checker_code"] = checker.Default
	call("PUT", fmt.Sprintf("bank/%d/program", prog.ID), authorTok, editKeep, 200)
}
