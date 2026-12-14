package classroomapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/judge"
	"eduoj.local/backend/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

func TestQuestionBankSecurityConcurrencyUpgradeAndIsolationQA(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("bank-qa-only-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO users(username,email,display_name,password_hash,global_role,is_active) VALUES
		('qa_admin','qa_admin@test.invalid','QA Admin',$1,'admin',true),
		('qa_author','qa_author@test.invalid','QA Author',$1,'user',true),
		('qa_teacher','qa_teacher@test.invalid','QA Teacher',$1,'user',true),
		('qa_student','qa_student@test.invalid','QA Student',$1,'user',true),
		('qa_inactive','qa_inactive@test.invalid','QA Inactive',$1,'user',false),
		('qa_mustchg','qa_mustchg@test.invalid','QA MustChg',$1,'user',true)`, string(hash))
	must(`INSERT INTO courses(slug,title,created_by,status,learning_open) VALUES('qa-bank-c1','题库课程一',3,'published',true);
		INSERT INTO course_members VALUES(1,3,'teacher'),(1,4,'student');
		INSERT INTO lessons(course_id,title,content_md,is_visible,asset_visible) VALUES(1,'第一课','正文',true,true)`)

	root := t.TempDir()
	h := (&classroomapi.Server{
		DB:            db,
		Cache:         cache,
		SigningKey:    bytes.Repeat([]byte("q"), 32),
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
			t.Fatalf("%s %s invalid json: %v (%s)", method, path, err, rr.Body.String())
		}
		return env.Data
	}
	login := func(name string) string {
		data := call("POST", "auth/login", "", map[string]string{"login": name, "password": "bank-qa-only-pass"}, 200)
		var out struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(data, &out) != nil || out.Token == "" {
			t.Fatalf("login %s missing token", name)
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

	adminTok := login("qa_admin")
	authorTok := login("qa_author")
	teacherTok := login("qa_teacher")
	studentTok := login("qa_student")

	var resetOut struct {
		Temp string `json:"temporary_password"`
	}
	if err := json.Unmarshal(call("POST", "admin/users/6/reset-password", adminTok, map[string]any{"current_password": "bank-qa-only-pass", "password_version": 1}, 200), &resetOut); err != nil || resetOut.Temp == "" {
		t.Fatalf("reset qa_mustchg failed: %v", err)
	}
	mustChgLogin := call("POST", "auth/login", "", map[string]string{"login": "qa_mustchg", "password": resetOut.Temp}, 200)
	var mustChgOut struct {
		Token string `json:"access_token"`
	}
	if json.Unmarshal(mustChgLogin, &mustChgOut) != nil || mustChgOut.Token == "" {
		t.Fatal("missing mustChg token")
	}
	mustChgTok := mustChgOut.Token

	// 1. Anonymous, forced-password-change, and duplicate query parameter checks.
	call("GET", "bank", "", nil, 401)
	call("GET", "bank/1", "", nil, 401)
	call("POST", "bank/programs", "", map[string]any{"title": "x"}, 401)
	call("GET", "bank", mustChgTok, nil, 403)
	call("GET", "bank?scope=mine&scope=shared", authorTok, nil, 400)
	call("GET", "bank?type=unknown", authorTok, nil, 400)
	call("GET", "bank?page=0", authorTok, nil, 400)

	// 2. Author creates bank choice + bank programming problem + testcases.
	choiceDraft := map[string]any{
		"type":           "single_choice",
		"title":          "质数判断",
		"prompt_md":      "下列哪个数是质数？",
		"options":        []string{"2", "4", "9"},
		"correct":        []int{0},
		"explanation_md": "2 是最小质数",
		"max_score":      10,
	}
	var createdChoice struct {
		ID       int64 `json:"id"`
		Revision int   `json:"revision"`
	}
	if err := json.Unmarshal(call("POST", "bank/choices", authorTok, choiceDraft, 201), &createdChoice); err != nil {
		t.Fatal(err)
	}
	progDraft := map[string]any{
		"title":           "双倍输出",
		"prompt_md":       "读入整数 $x$，输出 $2x$。",
		"max_score":       100,
		"time_limit_ms":   1000,
		"memory_limit_mb": 256,
		"languages":       []string{"python3", "cpp"},
		"starter_codes":   map[string]string{"python3": "# starter-secret-check"},
		"samples":         []map[string]string{{"input": "3", "output": "6"}},
	}
	var createdProg struct {
		ID              int64 `json:"id"`
		Revision        int   `json:"revision"`
		TemplateVersion int   `json:"template_version"`
		TestcaseVersion int   `json:"testcase_version"`
	}
	if err := json.Unmarshal(call("POST", "bank/programs", authorTok, progDraft, 201), &createdProg); err != nil {
		t.Fatal(err)
	}
	call("POST", fmt.Sprintf("exercises/%d/testcases?version=1", createdProg.ID), authorTok, makeZip("7", "14"), 201)

	var bankCases []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(call("GET", fmt.Sprintf("exercises/%d/testcases", createdProg.ID), authorTok, nil, 200), &bankCases); err != nil || len(bankCases) != 1 {
		t.Fatalf("expected 1 bank testcase, got %v (%v)", bankCases, err)
	}
	bankCaseID := bankCases[0].ID

	// 3. Even platform admin without grant cannot read/mutate another user's private bank items or testcases.
	call("GET", fmt.Sprintf("bank/%d", createdChoice.ID), adminTok, nil, 404)
	call("GET", fmt.Sprintf("bank/%d", createdProg.ID), adminTok, nil, 404)
	call("GET", fmt.Sprintf("exercises/%d/testcases", createdProg.ID), adminTok, nil, 403)
	call("GET", fmt.Sprintf("testcases/%d/preview", bankCaseID), adminTok, nil, 403)
	rr := rawCall("GET", fmt.Sprintf("testcases/%d/download?part=in", bankCaseID), adminTok, nil)
	if rr.Code != 403 {
		t.Fatalf("admin download private bank case got %d want 403", rr.Code)
	}
	call("POST", fmt.Sprintf("bank/%d/grants", createdProg.ID), adminTok, map[string]any{"username": "qa_teacher", "allow": true}, 403)

	// Self-grant and inactive user grant boundaries.
	call("POST", fmt.Sprintf("bank/%d/grants", createdProg.ID), authorTok, map[string]any{"username": "qa_author", "allow": true}, 400)
	call("POST", fmt.Sprintf("bank/%d/grants", createdProg.ID), authorTok, map[string]any{"username": "qa_inactive", "allow": true}, 404)
	call("POST", fmt.Sprintf("bank/%d/grants", createdProg.ID), authorTok, map[string]any{"username": "qa_inactive", "allow": false}, 200)

	// 4. Grant teacher: preview hides answers/explanations/starter_codes/grants and forbids bank testcase access.
	call("POST", fmt.Sprintf("bank/%d/grants", createdChoice.ID), authorTok, map[string]any{"username": "qa_teacher", "allow": true}, 200)
	call("POST", fmt.Sprintf("bank/%d/grants", createdProg.ID), authorTok, map[string]any{"username": "qa_teacher", "allow": true}, 200)

	grantedChoiceRaw := call("GET", fmt.Sprintf("bank/%d", createdChoice.ID), teacherTok, nil, 200)
	for _, forbidden := range []string{`"correct"`, `"explanation_md"`, `2 是最小质数`, `"grants"`} {
		if bytes.Contains(grantedChoiceRaw, []byte(forbidden)) {
			t.Fatalf("granted choice preview leaked %s: %s", forbidden, grantedChoiceRaw)
		}
	}
	grantedProgRaw := call("GET", fmt.Sprintf("bank/%d", createdProg.ID), teacherTok, nil, 200)
	for _, forbidden := range []string{`"starter_codes"`, `starter-secret-check`, `"grants"`, `"case_count"`} {
		if bytes.Contains(grantedProgRaw, []byte(forbidden)) {
			t.Fatalf("granted program preview leaked %s: %s", forbidden, grantedProgRaw)
		}
	}
	call("GET", fmt.Sprintf("exercises/%d/testcases", createdProg.ID), teacherTok, nil, 403)
	call("GET", fmt.Sprintf("testcases/%d/preview", bankCaseID), teacherTok, nil, 403)
	call("PATCH", fmt.Sprintf("testcases/%d", bankCaseID), teacherTok, map[string]any{"is_public": true}, 403)

	// 5. Author runs private trial, then verify isolation and legacy endpoint rejection on bank items.
	var trialOut struct {
		SubmissionID int64 `json:"submission_id"`
		RunID        int64 `json:"run_id"`
	}
	if err := json.Unmarshal(call("POST", fmt.Sprintf("bank/%d/trials", createdProg.ID), authorTok, map[string]any{
		"source_code":      "print(int(input())*2)",
		"language":         "python3",
		"template_version": 1,
		"testcase_version": 2,
		"revision":         1,
	}, 201), &trialOut); err != nil {
		t.Fatal(err)
	}
	// Bank trial must not leak into course review, submission, gradebook, or judge-queue endpoints.
	call("GET", fmt.Sprintf("submissions/%d", trialOut.SubmissionID), authorTok, nil, 404)
	call("GET", fmt.Sprintf("submissions/%d/runs", trialOut.SubmissionID), authorTok, nil, 404)
	call("GET", fmt.Sprintf("submissions/%d/runs", trialOut.SubmissionID), adminTok, nil, 404)
	qResp := call("GET", "admin/judge-queue?filter=pending", adminTok, nil, 200)
	if bytes.Contains(qResp, []byte(fmt.Sprintf(`"submission_id":%d`, trialOut.SubmissionID))) {
		t.Fatalf("bank trial leaked into admin judge-queue: %s", qResp)
	}
	// Legacy course-scoped mutation routes must reject bank exercises and bank trials cleanly (never 500/503).
	call("PUT", fmt.Sprintf("exercises/%d", createdChoice.ID), authorTok, map[string]any{
		"type": "single_choice", "title": "t", "prompt_md": "p", "options": []string{"a", "b"}, "correct": []int{0}, "max_score": 10, "revision": 1, "course_revision": 1,
	}, 404)
	call("PUT", fmt.Sprintf("exercises/%d/templates", createdProg.ID), authorTok, map[string]any{
		"languages": []string{"python3"}, "starter_codes": map[string]string{"python3": ""}, "template_version": 1,
	}, 404)
	call("PATCH", fmt.Sprintf("exercises/%d/visibility", createdProg.ID), authorTok, map[string]any{"is_visible": true, "course_revision": 1}, 404)
	call("PATCH", fmt.Sprintf("exercises/%d/grading", createdProg.ID), authorTok, map[string]any{"purpose": "graded", "max_score": 50, "revision": 1, "course_revision": 1}, 404)
	call("POST", fmt.Sprintf("exercises/%d/submissions", createdChoice.ID), authorTok, map[string]any{"answer": []int{0}, "revision": 1}, 403)
	call("POST", fmt.Sprintf("exercises/%d/submissions", createdProg.ID), authorTok, map[string]any{"language": "python3", "source_code": "print(1)", "template_version": 1}, 403)
	// Rejudge endpoints on bank exercises / bank trials must return 404 (not 503 NULL scan error).
	if rr := rawCall("POST", fmt.Sprintf("exercises/%d/rejudge", createdProg.ID), adminTok, map[string]any{"reason": "qa"}); rr.Code != 404 {
		t.Errorf("POST exercises/%d/rejudge on bank problem got %d want 404 body=%s", createdProg.ID, rr.Code, rr.Body.String())
	}
	if rr := rawCall("POST", fmt.Sprintf("submissions/%d/rejudge", trialOut.SubmissionID), adminTok, map[string]any{"reason": "qa"}); rr.Code != 404 {
		t.Errorf("POST submissions/%d/rejudge on bank trial got %d want 404 body=%s", trialOut.SubmissionID, rr.Code, rr.Body.String())
	}

	// 6. Link choice & programming to course 1, customize course grading & testcase visibility, then upgrade & rejudge.
	var linkChoice struct {
		ID             int64 `json:"id"`
		CourseRevision int64 `json:"course_revision"`
	}
	if err := json.Unmarshal(call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": createdChoice.ID, "lesson_id": 1, "bank_revision": 1, "course_revision": 1,
	}, 201), &linkChoice); err != nil {
		t.Fatal(err)
	}
	// Legacy choice edit on linked course exercise must be rejected.
	call("PUT", fmt.Sprintf("exercises/%d", linkChoice.ID), teacherTok, map[string]any{
		"type": "single_choice", "title": "hack", "prompt_md": "p", "options": []string{"a", "b"}, "correct": []int{0}, "max_score": 10, "revision": 1, "course_revision": linkChoice.CourseRevision,
	}, 404)
	// Course teacher changes linked choice to graded / max_score=20 and shows it.
	var gradePreview struct {
		Token string `json:"preview_token"`
	}
	if err := json.Unmarshal(call("POST", fmt.Sprintf("exercises/%d/grading/preview", linkChoice.ID), teacherTok, map[string]any{
		"purpose": "graded", "max_score": 20, "revision": 1, "course_revision": linkChoice.CourseRevision,
	}, 200), &gradePreview); err != nil {
		t.Fatal(err)
	}
	call("PATCH", fmt.Sprintf("exercises/%d/grading", linkChoice.ID), teacherTok, map[string]any{
		"purpose": "graded", "max_score": 20, "revision": 1, "course_revision": linkChoice.CourseRevision, "preview_token": gradePreview.Token,
	}, 200)
	call("PATCH", fmt.Sprintf("exercises/%d/visibility", linkChoice.ID), teacherTok, map[string]any{
		"is_visible": true, "course_revision": linkChoice.CourseRevision + 1,
	}, 200)
	// Student answers v1 choice ([0] -> correct, 20 points).
	cRes1 := call("POST", fmt.Sprintf("exercises/%d/submissions", linkChoice.ID), studentTok, map[string]any{
		"answer": []int{0}, "revision": 3,
	}, 201)
	if !bytes.Contains(cRes1, []byte(`"score":20`)) || !bytes.Contains(cRes1, []byte(`"correct"`)) {
		t.Fatalf("expected 20 correct on linked choice v1, got %s", cRes1)
	}
	// Author edits bank choice to v2 (correct changes to [1], max_score=99); course 1 stays pinned to v1 until upgraded.
	choiceDraft["correct"] = []int{1}
	choiceDraft["options"] = []string{"4", "7", "9"}
	choiceDraft["max_score"] = 99
	choiceDraft["revision"] = 1
	call("PUT", fmt.Sprintf("bank/%d/choice", createdChoice.ID), authorTok, choiceDraft, 200)
	// Explicit upgrade to v2 preserves purpose=graded, max_score=20, is_visible=true, and historical score.
	call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": createdChoice.ID, "lesson_id": 1, "bank_revision": 2,
		"course_revision": linkChoice.CourseRevision + 2, "exercise_id": linkChoice.ID,
	}, 201)
	// Stale revision rejected (409); new revision scores [1] as 20 (course max_score, not bank's 99).
	call("POST", fmt.Sprintf("exercises/%d/submissions", linkChoice.ID), studentTok, map[string]any{
		"answer": []int{1}, "revision": 3,
	}, 409)
	cRes2 := call("POST", fmt.Sprintf("exercises/%d/submissions", linkChoice.ID), studentTok, map[string]any{
		"answer": []int{1}, "revision": 4,
	}, 201)
	if !bytes.Contains(cRes2, []byte(`"score":20`)) || !bytes.Contains(cRes2, []byte(`"correct"`)) {
		t.Fatalf("expected upgraded linked choice to keep course max_score=20, got %s", cRes2)
	}

	// Link programming problem to course 1.
	var linkProg struct {
		ID             int64 `json:"id"`
		CourseRevision int64 `json:"course_revision"`
	}
	if err := json.Unmarshal(call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": createdProg.ID, "lesson_id": 1, "bank_revision": 2, "course_revision": linkChoice.CourseRevision + 3,
	}, 201), &linkProg); err != nil {
		t.Fatal(err)
	}
	// Legacy templates/testcases writes on linked course programming exercise must be blocked.
	call("PUT", fmt.Sprintf("exercises/%d/templates", linkProg.ID), teacherTok, map[string]any{
		"languages": []string{"python3"}, "starter_codes": map[string]string{"python3": ""}, "template_version": 1,
	}, 404)
	call("POST", fmt.Sprintf("exercises/%d/testcases?version=1", linkProg.ID), teacherTok, makeZip("1", "2"), 403)

	// Course teacher CAN list/preview/download linked course testcases and edit course-local public/note without touching bank source.
	var linkedCases []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(call("GET", fmt.Sprintf("exercises/%d/testcases", linkProg.ID), teacherTok, nil, 200), &linkedCases); err != nil || len(linkedCases) != 1 {
		t.Fatalf("expected 1 linked testcase, got %v (%v)", linkedCases, err)
	}
	call("GET", fmt.Sprintf("testcases/%d/preview", linkedCases[0].ID), teacherTok, nil, 200)
	call("PATCH", fmt.Sprintf("testcases/%d", linkedCases[0].ID), teacherTok, map[string]any{"is_public": true, "note": "仅本课备注"}, 200)
	var bankPublic bool
	var bankNote string
	if err := db.QueryRow("SELECT is_public,note FROM oj_testcases WHERE id=$1", bankCaseID).Scan(&bankPublic, &bankNote); err != nil || bankPublic || bankNote != "" {
		t.Fatalf("course testcase edit mutated bank source: public=%v note=%q err=%v", bankPublic, bankNote, err)
	}

	// Set course programming exercise visible + submit student code (print(999)), then author uploads v3 accepting 999,
	// teacher upgrades course 1, and triggers rejudge.
	call("PATCH", fmt.Sprintf("exercises/%d/visibility", linkProg.ID), teacherTok, map[string]any{
		"is_visible": true, "course_revision": linkProg.CourseRevision,
	}, 200)
	var studentSub struct {
		SubmissionID int64 `json:"submission_id"`
		RunID        int64 `json:"run_id"`
	}
	if err := json.Unmarshal(call("POST", fmt.Sprintf("exercises/%d/submissions", linkProg.ID), studentTok, map[string]any{
		"language": "python3", "source_code": "print(999)", "template_version": 1,
	}, 201), &studentSub); err != nil {
		t.Fatal(err)
	}
	call("POST", fmt.Sprintf("exercises/%d/testcases?version=2", createdProg.ID), authorTok, makeZip("5", "999"), 201)
	call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": createdProg.ID, "lesson_id": 1, "bank_revision": 3,
		"course_revision": linkProg.CourseRevision + 1, "exercise_id": linkProg.ID,
	}, 201)
	// Upgraded linked testcase resets is_public and note to new bank version defaults (false / "").
	var upgradedCases []struct {
		Public bool   `json:"is_public"`
		Note   string `json:"note"`
	}
	if err := json.Unmarshal(call("GET", fmt.Sprintf("exercises/%d/testcases", linkProg.ID), teacherTok, nil, 200), &upgradedCases); err != nil || len(upgradedCases) != 1 || upgradedCases[0].Public || upgradedCases[0].Note != "" {
		t.Fatalf("upgraded linked cases should reload bank defaults, got %+v (%v)", upgradedCases, err)
	}
	// If real sandbox is available (under test-m2a.sh), verify run 1 gets WA on old dataset, then rejudge gets AC on upgraded dataset.
	if tokenFile := os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE"); tokenFile != "" {
		tokenBytes, err := os.ReadFile(tokenFile)
		if err != nil {
			t.Fatal(err)
		}
		transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", os.Getenv("EDUOJ_TEST_SOCKET_DIR")+"/judge.sock")
		}}
		defer transport.CloseIdleConnections()
		worker := judge.Worker{
			DB: db, Cache: cache, Node: "qa-bank-node",
			Cases:   storage.FileStore{Source: os.DirFS(root), CacheDir: t.TempDir()},
			Sandbox: judge.Sandbox{URL: "http://localhost/run", Token: strings.TrimSpace(string(tokenBytes)), Client: &http.Client{Transport: transport}},
		}
		if err := worker.Grade(context.Background(), studentSub.RunID); err != nil {
			t.Fatal(err)
		}
		if sub1 := call("GET", fmt.Sprintf("submissions/%d", studentSub.SubmissionID), studentTok, nil, 200); !bytes.Contains(sub1, []byte(`"status":"WA"`)) {
			t.Fatalf("expected run 1 to grade WA on pinned v2 dataset, got %s", sub1)
		}
		call("POST", fmt.Sprintf("submissions/%d/rejudge", studentSub.SubmissionID), teacherTok, map[string]any{"reason": "upgrade rejudge"}, 202)
		var rejudgeRunID int64
		if err := db.QueryRow("SELECT max(id) FROM submission_judge_runs WHERE submission_id=$1", studentSub.SubmissionID).Scan(&rejudgeRunID); err != nil || rejudgeRunID <= studentSub.RunID {
			t.Fatalf("missing rejudge run: %d (%v)", rejudgeRunID, err)
		}
		if err := worker.Grade(context.Background(), rejudgeRunID); err != nil {
			t.Fatal(err)
		}
		if sub2 := call("GET", fmt.Sprintf("submissions/%d", studentSub.SubmissionID), studentTok, nil, 200); !bytes.Contains(sub2, []byte(`"status":"AC"`)) {
			t.Fatalf("expected rejudge run to grade AC on upgraded v3 dataset, got %s", sub2)
		}
	}

	// 7. Concurrency races: parallel program edits (one 200, one 409) & parallel testcase uploads (one 201, one 409).
	runRace := func(n int, fn func(i int) int) map[int]int {
		start := make(chan struct{})
		var wg sync.WaitGroup
		var mu sync.Mutex
		counts := map[int]int{}
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				code := fn(idx)
				mu.Lock()
				counts[code]++
				mu.Unlock()
			}(i)
		}
		close(start)
		wg.Wait()
		return counts
	}
	editRace := runRace(2, func(i int) int {
		body := map[string]any{
			"title": fmt.Sprintf("并发标题%d", i), "prompt_md": "并发题面",
			"max_score": 100, "time_limit_ms": 1000, "memory_limit_mb": 256,
			"languages": []string{"python3"}, "starter_codes": map[string]string{"python3": "# edit"},
			"samples": []map[string]string{}, "revision": 1, "template_version": 1,
		}
		return rawCall("PUT", fmt.Sprintf("bank/%d/program", createdProg.ID), authorTok, body).Code
	})
	if editRace[200] != 1 || editRace[409] != 1 {
		t.Fatalf("expected 1x200 and 1x409 on concurrent bank program edit, got %v", editRace)
	}
	zipRace := runRace(2, func(i int) int {
		return rawCall("POST", fmt.Sprintf("exercises/%d/testcases?version=3", createdProg.ID), authorTok, makeZip("2", "4")).Code
	})
	if zipRace[201] != 1 || zipRace[409] != 1 {
		t.Fatalf("expected 1x201 and 1x409 on concurrent bank testcase import, got %v", zipRace)
	}

	// Revoke race: concurrent revoke vs link must never error 5xx, and post-revoke link must return 404.
	var courseRevNow int64
	if err := db.QueryRow("SELECT revision FROM courses WHERE id=1").Scan(&courseRevNow); err != nil {
		t.Fatal(err)
	}
	var bankRevNow int64
	if err := db.QueryRow("SELECT bank_revision FROM exercises WHERE id=$1", createdProg.ID).Scan(&bankRevNow); err != nil {
		t.Fatal(err)
	}
	revokeRace := runRace(2, func(i int) int {
		if i == 0 {
			return rawCall("POST", fmt.Sprintf("bank/%d/grants", createdProg.ID), authorTok, map[string]any{"username": "qa_teacher", "allow": false}).Code
		}
		return rawCall("POST", "courses/1/bank-items", teacherTok, map[string]any{
			"source_id": createdProg.ID, "lesson_id": 1, "bank_revision": bankRevNow, "course_revision": courseRevNow,
		}).Code
	})
	if revokeRace[200] != 1 || (revokeRace[201]+revokeRace[404] != 1) {
		t.Fatalf("unexpected revoke vs link race outcomes: %v", revokeRace)
	}
	if err := db.QueryRow("SELECT revision FROM courses WHERE id=1").Scan(&courseRevNow); err != nil {
		t.Fatal(err)
	}
	call("POST", "courses/1/bank-items", teacherTok, map[string]any{
		"source_id": createdProg.ID, "lesson_id": 1, "bank_revision": bankRevNow, "course_revision": courseRevNow,
	}, 404)

	// 8. Global audit captures bank.grant and bank.revoke under teaching category with zero answer/source leakage.
	auditRaw := call("GET", "admin/audit?group=teaching&page_size=50", adminTok, nil, 200)
	if !bytes.Contains(auditRaw, []byte(`"action":"bank.grant"`)) || !bytes.Contains(auditRaw, []byte(`"action":"bank.revoke"`)) {
		t.Fatalf("expected bank.grant and bank.revoke in admin audit, got %s", auditRaw)
	}
	for _, secret := range []string{"2 是最小质数", "starter-secret-check", "仅本课备注", "print(999)"} {
		if bytes.Contains(auditRaw, []byte(secret)) {
			t.Fatalf("admin audit leaked sensitive text %q: %s", secret, auditRaw)
		}
	}
}
