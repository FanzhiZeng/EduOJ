package classroomapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/teaching"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func TestM3LanguagesTemplatesAndCEFencing(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run test-m2a.sh for isolated services")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_languages_qa?host="+dir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 7})
	defer cache.Close()
	ctx := context.Background()
	if err = teaching.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	app := classroomapi.Server{
		DB:         db,
		Cache:      cache,
		SigningKey: bytes.Repeat([]byte("l"), 32),
	}
	h := app.Handler()

	const pass = "qa-m3-languages-password"
	var ipSeq atomic.Int64
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		var reader io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, "https://classroom.test/api/v1"+path, reader)
		n := ipSeq.Add(1)
		req.RemoteAddr = fmt.Sprintf("198.19.0.%d:44321", (n%250)+1)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var res struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s %s invalid json: %v", method, path, err)
		}
		return res.Data
	}
	mustID := func(b json.RawMessage) int64 {
		t.Helper()
		var v struct{ ID int64 }
		if err := json.Unmarshal(b, &v); err != nil || v.ID == 0 {
			t.Fatalf("expected non-zero id, got %s", b)
		}
		return v.ID
	}

	adminHash, err := bcrypt.GenerateFromPassword([]byte(pass), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO users(username,email,display_name,password_hash,global_role)
		VALUES ('lang_admin','lang_admin@example.invalid','Lang Admin',$1,'admin') ON CONFLICT(username) DO NOTHING`, string(adminHash)); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	for _, name := range []string{"lang_admin", "lang_teacher_a", "lang_teacher_b", "lang_ta", "lang_stu"} {
		if name != "lang_admin" {
			call("POST", "/auth/register", "", map[string]string{
				"username": name,
				"email":    name + "@example.invalid",
				"password": pass,
			}, 201)
		}
		data := call("POST", "/auth/login", "", map[string]string{"login": name, "password": pass}, 200)
		var login struct {
			Token string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &login); err != nil {
			t.Fatal(err)
		}
		tokens[name] = login.Token
	}

	courseA := mustID(call("POST", "/courses", tokens["lang_admin"], map[string]string{"visibility": "public", "enrollment_mode": "self", "slug": "lang-course-a", "title": "多语言课程 A", "teacher": "lang_teacher_a"}, 201))
	baseA := fmt.Sprintf("/courses/%d", courseA)
	call("PUT", baseA+"/members", tokens["lang_teacher_a"], map[string]string{"login": "lang_ta", "role": "ta"}, 200)
	lessonA := mustID(call("POST", baseA+"/lessons", tokens["lang_teacher_a"], map[string]any{
		"title":        "编译课",
		"content_type": "markdown",
		"content_md":   "# 多语言",
		"is_published": true,
	}, 201))
	call("PATCH", baseA+"/learning-access", tokens["lang_teacher_a"], map[string]any{"learning_open": true, "revision": 1}, 200)
	call("POST", baseA+"/join", tokens["lang_stu"], nil, 200)

	var exerciseID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published)
		VALUES ($1,$2,'多语言求和','输出两数之和',100,true) RETURNING id`, courseA, lessonA).Scan(&exerciseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_problems(exercise_id,testcase_version,time_limit_ms,memory_limit_mb,samples_json)
		VALUES ($1,1,1000,128,'[]')`, exerciseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes)
		VALUES ($1,1,1,'seed/1.in','seed/1.out',4,2)`, exerciseID); err != nil {
		t.Fatal(err)
	}

	tplPath := fmt.Sprintf("/exercises/%d/templates", exerciseID)
	subPath := fmt.Sprintf("/exercises/%d/submissions", exerciseID)

	// 1. Template permissions & cross-course rejection.
	validTpl := map[string]any{
		"template_version": 1,
		"languages":        []string{"c", "cpp"},
		"starter_codes": map[string]string{
			"c":       "/* C starter */",
			"cpp":     "// CPP starter",
			"python3": "# Hidden Python starter",
		},
	}
	call("PUT", tplPath, tokens["lang_stu"], validTpl, 403)
	call("PUT", tplPath, tokens["lang_teacher_b"], validTpl, 403)

	// Validation errors.
	call("PUT", tplPath, tokens["lang_ta"], map[string]any{"template_version": 1, "languages": []string{}}, 400)
	call("PUT", tplPath, tokens["lang_ta"], map[string]any{"template_version": 1, "languages": []string{"c", "c"}}, 400)
	call("PUT", tplPath, tokens["lang_ta"], map[string]any{"template_version": 1, "languages": []string{"rust"}}, 400)
	call("PUT", tplPath, tokens["lang_ta"], map[string]any{
		"template_version": 1,
		"languages":        []string{"c"},
		"starter_codes":    map[string]string{"c": "bad\x00code"},
	}, 400)
	call("PUT", tplPath, tokens["lang_ta"], map[string]any{
		"template_version": 1,
		"languages":        []string{"c"},
		"starter_codes":    map[string]string{"c": strings.Repeat("x", 65537)},
	}, 400)

	// TA saves v2 (disabling python3); stale v1 edit gets 409.
	v2Resp := call("PUT", tplPath, tokens["lang_ta"], validTpl, 200)
	var v2 struct {
		Version int `json:"template_version"`
	}
	if err := json.Unmarshal(v2Resp, &v2); err != nil || v2.Version != 2 {
		t.Fatalf("expected template_version=2, got %s", v2Resp)
	}
	call("PUT", tplPath, tokens["lang_teacher_a"], validTpl, 409)

	// Student sees only enabled languages' starter codes; TA still sees disabled python3 template.
	stuCourse := call("GET", baseA, tokens["lang_stu"], nil, 200)
	if !bytes.Contains(stuCourse, []byte("/* C starter */")) || bytes.Contains(stuCourse, []byte("# Hidden Python starter")) {
		t.Fatalf("disabled language starter leaked or missing enabled starter: %s", stuCourse)
	}
	taCourse := call("GET", baseA, tokens["lang_ta"], nil, 200)
	if !bytes.Contains(taCourse, []byte("# Hidden Python starter")) {
		t.Fatalf("staff should retain disabled language starter code: %s", taCourse)
	}

	// 2. Disabled language -> 403; stale template_version -> 409; valid C submit -> 201 with pinned template_version.
	call("POST", subPath, tokens["lang_stu"], map[string]any{"language": "python3", "source_code": "print(1)", "template_version": 2}, 403)
	call("POST", subPath, tokens["lang_stu"], map[string]any{"language": "c", "source_code": "int main(){return 0;}", "template_version": 1}, 409)
	if keys, err := cache.Keys(ctx, "eduoj:rate:submit:*").Result(); err == nil && len(keys) > 0 {
		if err := cache.Del(ctx, keys...).Err(); err != nil {
			t.Fatal(err)
		}
	}
	sub1Data := call("POST", subPath, tokens["lang_stu"], map[string]any{"language": "c", "source_code": "int main(){return 0;}", "template_version": 2}, 201)
	var sub1 struct {
		SID int64 `json:"submission_id"`
		Run int64 `json:"run_id"`
	}
	if err := json.Unmarshal(sub1Data, &sub1); err != nil || sub1.SID == 0 {
		t.Fatalf("unexpected sub1: %s", sub1Data)
	}
	var savedLang string
	var savedTplVer int
	if err := db.QueryRowContext(ctx, "SELECT language,template_version FROM exercise_submissions WHERE id=$1", sub1.SID).Scan(&savedLang, &savedTplVer); err != nil {
		t.Fatal(err)
	}
	if savedLang != "c" || savedTplVer != 2 {
		t.Fatalf("persisted lang=%q tplVer=%d, want c / 2", savedLang, savedTplVer)
	}

	// Re-enable python3 (v3) and verify legacy client omitting template_version (0) still succeeds!
	call("PUT", tplPath, tokens["lang_teacher_a"], map[string]any{
		"template_version": 2,
		"languages":        []string{"python3", "c", "cpp"},
		"starter_codes":    map[string]string{},
	}, 200)
	legacyData := call("POST", subPath, tokens["lang_stu"], map[string]any{"language": "python3", "source_code": "print(1)"}, 201)
	var legacySub struct {
		SID int64 `json:"submission_id"`
		Run int64 `json:"run_id"`
	}
	_ = json.Unmarshal(legacyData, &legacySub)
	if legacySub.SID == 0 {
		t.Fatalf("legacy submit failed: %s", legacyData)
	}

	// 3. AC (100) followed by CE (0): CE returns diagnostic & empty cases, gradebook preserves 100.
	c1, ok, err := teaching.ClaimRun(ctx, db, sub1.Run, "vm2")
	if err != nil || !ok {
		t.Fatalf("claim sub1: ok=%v err=%v", ok, err)
	}
	if done, err := teaching.FinishRun(ctx, db, c1, []teaching.CaseResult{{Number: 1, Status: "AC", TimeMS: 3, MemoryKB: 1024}}); err != nil || !done {
		t.Fatalf("finish sub1 AC: done=%v err=%v", done, err)
	}

	c2, ok, err := teaching.ClaimRun(ctx, db, legacySub.Run, "vm3")
	if err != nil || !ok {
		t.Fatalf("claim sub2: ok=%v err=%v", ok, err)
	}
	const diag = "main.py:1: SyntaxError: invalid syntax"
	if done, err := teaching.FinishPreparation(ctx, db, c2, "CE", diag); err != nil || !done {
		t.Fatalf("finish sub2 CE: done=%v err=%v", done, err)
	}
	verdict2 := call("GET", fmt.Sprintf("/submissions/%d", legacySub.SID), tokens["lang_stu"], nil, 200)
	var v2Res struct {
		Status        string   `json:"status"`
		Score         *float64 `json:"score"`
		CompileOutput string   `json:"compile_output"`
		Cases         []any    `json:"cases"`
	}
	if err := json.Unmarshal(verdict2, &v2Res); err != nil {
		t.Fatal(err)
	}
	if v2Res.Status != "CE" || v2Res.Score == nil || *v2Res.Score != 0 || v2Res.CompileOutput != diag || len(v2Res.Cases) != 0 {
		t.Fatalf("unexpected CE verdict: %+v", v2Res)
	}
	var grades []struct {
		Exercise int64   `json:"exercise_id"`
		Score    float64 `json:"score"`
	}
	_ = json.Unmarshal(call("GET", baseA+"/gradebook", tokens["lang_stu"], nil, 200), &grades)
	if len(grades) != 1 || grades[0].Score != 100 {
		t.Fatalf("expected gradebook to preserve highest score 100 after CE, got %+v", grades)
	}

	// 4. Stale worker fencing on FinishPreparation: expired vm2 attempt cannot overwrite vm3 takeover!
	sub3Data := call("POST", subPath, tokens["lang_teacher_a"], map[string]any{"language": "cpp", "source_code": "int main(){return 0;}", "template_version": 3}, 201)
	var sub3 struct {
		SID int64 `json:"submission_id"`
		Run int64 `json:"run_id"`
	}
	_ = json.Unmarshal(sub3Data, &sub3)
	staleClaim, ok, err := teaching.ClaimRun(ctx, db, sub3.Run, "vm2")
	if err != nil || !ok {
		t.Fatalf("claim sub3 vm2: ok=%v err=%v", ok, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE submission_judge_runs SET lease_expires_at=now()-interval '5 seconds' WHERE id=$1", sub3.Run); err != nil {
		t.Fatal(err)
	}
	newClaim, ok, err := teaching.ClaimRun(ctx, db, sub3.Run, "vm3")
	if err != nil || !ok || newClaim.Attempt != staleClaim.Attempt+1 {
		t.Fatalf("takeover sub3 vm3: ok=%v claim=%+v err=%v", ok, newClaim, err)
	}
	if wrote, err := teaching.FinishPreparation(ctx, db, staleClaim, "CE", "stale worker error"); err != nil || wrote {
		t.Fatalf("stale FinishPreparation must be rejected: wrote=%v err=%v", wrote, err)
	}
	if wrote, err := teaching.FinishRun(ctx, db, newClaim, []teaching.CaseResult{{Number: 1, Status: "AC", TimeMS: 2, MemoryKB: 512}}); err != nil || !wrote {
		t.Fatalf("active vm3 FinishRun should succeed: wrote=%v err=%v", wrote, err)
	}
	verdict3 := call("GET", fmt.Sprintf("/submissions/%d", sub3.SID), tokens["lang_teacher_a"], nil, 200)
	if !bytes.Contains(verdict3, []byte(`"status":"AC"`)) || !bytes.Contains(verdict3, []byte(`"judge_node":"vm3"`)) || bytes.Contains(verdict3, []byte("stale worker error")) {
		t.Fatalf("unexpected sub3 verdict after stale CE fencing: %s", verdict3)
	}
}
