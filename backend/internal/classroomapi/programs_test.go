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
	"path/filepath"
	"strings"
	"testing"

	"eduoj.local/backend/internal/classroomapi"
	"eduoj.local/backend/internal/judge"
	"eduoj.local/backend/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

func TestProblemStudio(t *testing.T) {
	db, cache := openIsolatedResetLab(t)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("studio-test-only"), bcrypt.MinCost)
	must(`INSERT INTO users(username,email,display_name,password_hash)
 SELECT n,n||'@test.invalid',n,$1 FROM unnest(ARRAY['teacher','tutor','student','other']) n`, string(hash))
	must(`INSERT INTO courses(slug,title,created_by,status,learning_open) VALUES('new','新课程',1,'published',true),('other','其他课程',4,'published',true);
 INSERT INTO course_members VALUES(1,1,'teacher'),(1,2,'ta'),(1,3,'student'),(2,4,'teacher');
 INSERT INTO lessons(course_id,title,content_md,is_visible,asset_visible) VALUES (1,'课时一','',true,true),(2,'外部课时','',true,true)`)
	root := t.TempDir()
	h := (&classroomapi.Server{DB: db, Cache: cache, SigningKey: bytes.Repeat([]byte("x"), 32), CaseDirectory: root}).Handler()
	call := func(method, path, token string, body any, want int) json.RawMessage {
		t.Helper()
		raw, zipBody := body.([]byte)
		if !zipBody {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		if zipBody {
			req.Header.Set("Content-Type", "application/zip")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s got %d want %d %s", method, path, rr.Code, want, rr.Body.String())
		}
		var response struct{ Data json.RawMessage }
		if json.Unmarshal(rr.Body.Bytes(), &response) != nil {
			t.Fatal("invalid response")
		}
		return response.Data
	}
	login := func(name string) string {
		data := call("POST", "auth/login", "", map[string]string{"login": name, "password": "studio-test-only"}, 200)
		var result struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(data, &result) != nil || result.Token == "" {
			t.Fatal("no session")
		}
		return result.Token
	}
	teacher, ta, student, other := login("teacher"), login("tutor"), login("student"), login("other")

	const path = "bank/programs"
	draft := map[string]any{"title": "平方", "prompt_md": "计算 $x^2$", "max_score": 100, "time_limit_ms": 1000, "memory_limit_mb": 256,
		"languages": []string{"python3", "cpp"}, "starter_codes": map[string]string{"python3": "n=int(input())"},
		"samples": []map[string]string{{"input": "3", "output": "9"}, {"input": "4", "output": "16"}}}
	for k, v := range map[string]any{"time_limit_ms": 99, "memory_limit_mb": 513, "languages": []string{"c", "c"}, "samples": []map[string]string{{"input": "", "output": ""}}, "max_score": 0, "prompt_md": " "} {
		old := draft[k]
		draft[k] = v
		call("POST", path, student, draft, 400)
		draft[k] = old
	}
	problem := func(data json.RawMessage) int {
		var v struct{ ID int }
		if json.Unmarshal(data, &v) != nil || v.ID < 1 {
			t.Fatal("missing id")
		}
		return v.ID
	}
	id := problem(call("POST", path, student, draft, 201))
	source := fmt.Sprintf("bank/%d", id)
	ex := fmt.Sprintf("exercises/%d", id)
	call("GET", source, teacher, nil, 404)
	call("GET", ex+"/testcases", teacher, nil, 403)
	call("GET", "bank?type=programming", student, nil, 200)
	b := map[string]any{"source_id": id, "bank_revision": 1, "lesson_id": 1, "course_revision": 1}
	const add = "courses/1/bank-items"
	call("POST", add, student, b, 403)
	call("POST", add, teacher, b, 404)
	grant := func(name string, allow bool) {
		call("POST", source+"/grants", student, map[string]any{"username": name, "allow": allow}, 200)
	}
	grant("teacher", true)
	grant("tutor", true)
	grant("other", true)
	call("POST", add, teacher, b, 409)
	draft["title"] = "整数平方"
	draft["revision"] = 1
	draft["template_version"] = 1
	draft["starter_codes"] = map[string]string{"python3": "# start"}
	call("PUT", source+"/program", teacher, draft, 403)
	call("PUT", source+"/program", student, draft, 200)
	call("PUT", source+"/program", student, draft, 409)
	call("POST", ex+"/testcases?version=1", student, []byte("invalid zip"), 400)
	bundle := func(input, output string) []byte {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for name, value := range map[string]string{"1.in": input, "1.out": output} {
			file, err := w.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(file, value)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	data1 := bundle("-17", "289")
	call("POST", ex+"/testcases?version=1", student, data1, 201)
	call("POST", ex+"/testcases?version=1", student, data1, 409)
	call("POST", ex+"/testcases?version=2", teacher, data1, 403)
	trial := map[string]any{"source_code": "print(int(input())**2)", "language": "python3", "template_version": 2, "testcase_version": 2, "revision": 2}
	call("POST", source+"/trials", teacher, trial, 403)
	call("POST", source+"/trials", student, trial, 201)
	call("GET", "bank/trials/1", teacher, nil, 404)
	call("GET", "bank/trials/1", student, nil, 200)
	workerCache := t.TempDir()
	getWorker := func() judge.Worker {
		t.Helper()
		file := os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE")

		token, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", os.Getenv("EDUOJ_TEST_SOCKET_DIR")+"/judge.sock")
		}}
		t.Cleanup(transport.CloseIdleConnections)
		worker := judge.Worker{DB: db, Cache: cache, Node: "bank-check", Cases: storage.FileStore{Source: os.DirFS(root), CacheDir: workerCache},
			Sandbox: judge.Sandbox{URL: "http://localhost/run", Token: strings.TrimSpace(string(token)), Client: &http.Client{Transport: transport}}}
		return worker
	}
	live := os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE") != ""
	grade := func(run int64, endpoint, expected string) {
		t.Helper()
		if !live {
			return
		}
		if err := getWorker().Grade(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		data := call("GET", endpoint, student, nil, 200)
		var result struct{ Status string }
		if json.Unmarshal(data, &result) != nil || result.Status != expected {
			t.Fatalf("sandbox %s expected %s got %s", endpoint, expected, data)
		}
		t.Log("real sandbox", endpoint, result.Status)
	}
	grade(1, "bank/trials/1", "AC")
	call("POST", add, teacher, b, 409)
	b["bank_revision"] = 3
	b["lesson_id"] = 2
	call("POST", add, teacher, b, 404)
	b["lesson_id"] = 1
	linked := problem(call("POST", add, ta, b, 201))
	b["lesson_id"] = 2
	problem(call("POST", "courses/2/bank-items", other, b, 201))
	dirs, err := os.ReadDir(filepath.Join(root, "imports"))
	if err != nil || len(dirs) != 1 {
		t.Fatal("import wrote duplicate files")
	}
	var variants, paths, refs int
	if err := db.QueryRow("SELECT count(distinct bank_version_id),count(distinct input_rel_path),count(*) FROM exercises e JOIN oj_testcases t ON e.id=t.exercise_id").Scan(&variants, &paths, &refs); err != nil || variants != 1 || paths != 1 || refs != 3 {
		t.Fatalf("missing shared version %d %d %d %v", variants, paths, refs, err)
	}
	if bytes.Contains(call("GET", "courses/1", student, nil, 200), []byte("整数平方")) {
		t.Fatal("hidden exercise leaked")
	}
	placed := fmt.Sprintf("exercises/%d", linked)
	call("PATCH", placed+"/visibility", teacher, map[string]any{"course_revision": 2, "is_visible": true}, 200)
	detail := call("GET", "courses/1", student, nil, 200)
	for _, expected := range []string{"整数平方", "practice", "# start", "16", "计算"} {
		if !bytes.Contains(detail, []byte(expected)) {
			t.Fatalf("missing %s: %s", expected, detail)
		}
	}
	if bytes.Contains(detail, []byte("-17")) || bytes.Contains(detail, []byte("289")) {
		t.Fatal("private cases leaked")
	}
	if v := string(call("GET", placed+"/testcases", student, nil, 200)); v != "[]" {
		t.Fatal("testcases public by default")
	}
	call("POST", placed+"/submissions", student, map[string]any{"source_code": "print(1)", "language": "python3", "template_version": 1}, 201)
	// A new dataset accepting print(1) must not affect pending submissions.
	call("POST", ex+"/testcases?version=2", student, bundle("1", "1"), 201)
	grade(2, "submissions/2", "WA")
	if os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE") != "" {
		cached, err := filepath.Glob(filepath.Join(workerCache, "*", "v*"))
		if err != nil || len(cached) != 1 || cached[0] != filepath.Join(workerCache, fmt.Sprint(id), "v2") {
			t.Fatalf("expected one shared worker cache: %v %v", cached, err)
		}
	}
	draft["title"] = "新版本"
	draft["prompt_md"] = "新题面"
	draft["revision"] = 2
	draft["template_version"] = 2
	const custom = `#include "testlib.h"
int main(int argc, char** argv) {
    registerTestlibCmd(argc,argv);
    long long n=inf.readLong();
    long long x=ouf.readLong(-10000LL,10000LL);
    if(x*x==n) quitf(_ok,"valid");
    quitf(_wa,"invalid");
}`
	draft["checker_code"] = custom
	call("PUT", source+"/program", student, draft, 409)
	call("GET", "checker/template", student, nil, 200)
	compile := func(code, want string) {
		t.Helper()
		build := problem(call("POST", "checker/builds", student, map[string]string{"code": code}, 202))
		route := fmt.Sprintf("checker/builds/%d", build)
		call("GET", route, teacher, nil, 404)
		call("POST", "checker/builds", student, map[string]string{"code": code}, 409)
		ok, err := getWorker().BuildOne(context.Background())
		if !ok || err != nil {
			t.Fatalf("build %v %v", ok, err)
		}
		data := call("GET", route, student, nil, 200)
		var output struct{ Status string }
		if json.Unmarshal(data, &output) != nil || output.Status != want {
			t.Fatalf("build expected %s got %.600s", want, data)
		}
		t.Log("checker build", want)
	}
	if live {
		compile("int main( {", "CE")
		compile(custom, "OK")
		draft["checker_code"] = custom + " "
		call("PUT", source+"/program", student, draft, 409)
		draft["checker_code"] = custom
	} else {
		delete(draft, "checker_code")
	}
	call("PUT", source+"/program", student, draft, 200)
	if bytes.Contains(call("GET", "courses/1", student, nil, 200), []byte("新题面")) {
		t.Fatal("implicit revision upgrade")
	}
	b["exercise_id"] = linked
	b["lesson_id"] = 1
	b["course_revision"] = 3
	b["bank_revision"] = 5
	grant("teacher", false)
	call("POST", add, teacher, b, 404)
	call("POST", add, ta, b, 201)
	if !bytes.Contains(call("GET", "courses/1", student, nil, 200), []byte("新题面")) {
		t.Fatal("explicit upgrade failed")
	}
	var n int
	err = db.QueryRow(`select count(*) from exercises e join oj_problems p on e.id=p.exercise_id
 join oj_testcases t on t.exercise_id=e.id and t.testcase_version=p.testcase_version
 join oj_testcases src on src.id=t.source_testcase_id and src.exercise_id=$1
 where (e.course_id=1 and src.testcase_version=3) or (e.course_id=2 and src.testcase_version=2)`, id).Scan(&n)
	if err != nil || n != 2 {
		t.Fatalf("independent pins: rows=%d err=%v", n, err)
	}
	if live {
		if bytes.Contains(call("GET", source, ta, nil, 200), []byte("checker_code")) || bytes.Contains(call("GET", "courses/1", student, nil, 200), []byte("checker_code")) {
			t.Fatal("checker source leaked")
		}
		if !bytes.Contains(call("GET", source, student, nil, 200), []byte("registerTestlibCmd")) {
			t.Fatal("author lost checker")
		}
		cache.Del(context.Background(), "eduoj:rate:submit:3")
		call("POST", placed+"/submissions", student, map[string]any{"source_code": "print(-1)", "language": "python3", "template_version": 2}, 201)
		const broken = "int main(){return 3;}"
		compile(broken, "OK")
		draft["checker_code"] = broken
		draft["revision"] = 3
		call("PUT", source+"/program", student, draft, 200)
		grade(3, "submissions/3", "AC")
		trial["revision"] = 4
		trial["testcase_version"] = 3
		call("POST", source+"/trials", student, trial, 201)
		grade(4, "bank/trials/4", "SE")
		call("POST", "submissions/3/rejudge", teacher, map[string]string{"reason": "checker pin"}, 202)
		grade(5, "submissions/3", "AC")
		var pinned bool
		if err := db.QueryRow("SELECT (SELECT checker_id FROM submission_judge_runs WHERE id=5)=(SELECT checker_id FROM submission_judge_runs WHERE id=3) AND (SELECT score IS NULL AND status='SE' FROM submission_judge_runs WHERE id=4)").Scan(&pinned); err != nil || !pinned {
			t.Fatalf("checker pin %v", err)
		}
	}
	for i, kind := range []string{"single_choice", "multiple_choice"} {
		correct := []int{0}
		if i == 1 {
			correct = []int{0, 1}
		}
		choice := map[string]any{"title": "选出偶数", "prompt_md": "选偶数", "type": kind, "options": []string{"2", "4", "1"}, "correct": correct, "max_score": 10}
		cid := problem(call("POST", "bank/choices", teacher, choice, 201))
		link := problem(call("POST", add, teacher, map[string]any{"source_id": cid, "lesson_id": 1, "course_revision": 4 + i*2, "bank_revision": 1}, 201))
		ref := fmt.Sprintf("exercises/%d", link)
		call("PATCH", ref+"/visibility", teacher, map[string]any{"course_revision": 5 + i*2, "is_visible": true}, 200)
		res := call("POST", ref+"/submissions", student, map[string]any{"answer": correct, "revision": 2}, 201)
		if !bytes.Contains(res, []byte(`"correct"`)) {
			t.Fatal(string(res))
		}
	}
	must("UPDATE courses SET archived_at=now() WHERE id=1")
	call("POST", add, ta, b, 403)
}
