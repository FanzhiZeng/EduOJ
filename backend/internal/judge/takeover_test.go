package judge

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	"eduoj.local/backend/internal/teaching/demo"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

// Pause a real result between sandbox execution and the fenced transaction,
// instead of stopping a lab service that might be running another student's work.
func TestTakeoverAcrossSandboxes(t *testing.T) {
	if os.Getenv("EDUOJ_TEST_BOTH_JUDGES") != "1" {
		t.Skip("requires test-m2a.sh both")
	}
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_m2a_takeover?host="+dir+"&user=eduoj_test")
	must(err)
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 2})
	defer cache.Close()
	must(teaching.Migrate(ctx, db))
	var owner int64
	must(db.QueryRowContext(ctx, "INSERT INTO users(username,email,display_name,password_hash) VALUES ('owner','owner@example.invalid','Owner','disabled') RETURNING id").Scan(&owner))
	must(demo.Install(ctx, db, "owner"))
	var course, exercise int64
	must(db.QueryRowContext(ctx, "SELECT course_id,id FROM exercises WHERE type='programming'").Scan(&course, &exercise))
	_, err = db.ExecContext(ctx, "UPDATE courses SET status='published',learning_open=true WHERE id=$1", course)
	must(err)
	_, err = db.ExecContext(ctx, "UPDATE lessons SET is_published=true,is_visible=true WHERE course_id=$1", course)
	must(err)
	_, err = db.ExecContext(ctx, "UPDATE exercises SET is_published=true,is_visible=true WHERE id=$1", exercise)
	must(err)
	_, run, err := teaching.Submit(ctx, db, owner, exercise, "print(int(input())+int(input()))")
	must(err)
	cases, err := fs.Sub(demo.Content, "testcases")
	must(err)
	worker := func(node string) Worker {
		home, err := os.UserHomeDir()
		must(err)
		token, err := os.ReadFile(filepath.Join(home, ".config", "eduoj", "m2a", node+".token"))
		must(err)
		tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, node+".sock"))
		}}
		t.Cleanup(tr.CloseIdleConnections)
		return Worker{DB: db, Cache: cache, Node: node, Cases: storage.FileStore{Source: cases, CacheDir: t.TempDir()}, Sandbox: Sandbox{URL: "http://localhost/run", Token: strings.TrimSpace(string(token)), Client: &http.Client{Transport: tr}}}
	}
	dispatch := func() {
		t.Helper()
		ok, err := teaching.DispatchOne(ctx, db, cache)
		must(err)
		if !ok {
			t.Fatal("nothing dispatched")
		}
		id, ok, err := teaching.NextRun(ctx, cache)
		must(err)
		if !ok || id != run {
			t.Fatal("unexpected delivery")
		}
	}
	dispatch()
	c, ok, err := teaching.ClaimRun(ctx, db, run, "vm2")
	must(err)
	if !ok {
		t.Fatal("vm2 claim failed")
	}
	held, err := worker("vm2").evaluate(ctx, c)
	must(err)
	for _, r := range held {
		if r.Status != "AC" {
			t.Fatalf("first sandbox result: %v", r)
		}
	}
	_, ok, err = teaching.ClaimRun(ctx, db, run, "vm3")
	must(err)
	if ok {
		t.Fatal("early takeover succeeded")
	}
	_, err = db.ExecContext(ctx, "UPDATE submission_judge_runs SET lease_expires_at=now()-interval '1 second' WHERE id=$1", run)
	must(err)
	_, err = db.ExecContext(ctx, "UPDATE judge_jobs SET next_retry_at=now() WHERE run_id=$1", run)
	must(err)
	dispatch()
	must(worker("vm3").Grade(ctx, run))
	ok, err = teaching.FinishRun(ctx, db, c, held)
	must(err)
	if ok {
		t.Fatal("vm2 late write accepted")
	}
	var verdict, node, job string
	var attempt, score int
	must(db.QueryRowContext(ctx, `SELECT r.status,r.claimed_by,r.claim_attempt,g.score::integer,j.dispatch_status
     FROM submission_judge_runs r JOIN judge_jobs j ON j.run_id=r.id CROSS JOIN exercise_grades g WHERE r.id=$1`, run).Scan(&verdict, &node, &attempt, &score, &job))
	if verdict != "AC" || node != "vm3" || attempt != 2 || score != 100 || job != "done" {
		t.Fatalf("unexpected final state: %s %s %d %d %s", verdict, node, attempt, score, job)
	}

	// An unavailable sandbox must leave the outbox open for another node.
	// The real replacement also checks trailing blanks and empty lines in stdout.
	_, run, err = teaching.Submit(ctx, db, owner, exercise, "print(int(input())+int(input()),end='  \\n\\n')")
	must(err)
	dispatch()
	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer offline.Close()
	bad := worker("vm2")
	bad.Sandbox = Sandbox{URL: offline.URL, Client: offline.Client(), Token: "fixture"}
	if err = bad.Grade(ctx, run); !errors.Is(err, errSandboxUnavailable) {
		t.Fatalf("expected recoverable sandbox error, got %v", err)
	}
	must(db.QueryRowContext(ctx, "SELECT r.status,j.dispatch_status FROM submission_judge_runs r JOIN judge_jobs j ON j.run_id=r.id WHERE r.id=$1", run).Scan(&verdict, &job))
	if verdict != "Judging" || job == "done" {
		t.Fatal("temporary failure closed a student submission")
	}
	_, err = db.ExecContext(ctx, "UPDATE submission_judge_runs SET lease_expires_at=now()-interval '1 second' WHERE id=$1", run)
	must(err)
	_, err = db.ExecContext(ctx, "UPDATE judge_jobs SET next_retry_at=now() WHERE run_id=$1", run)
	must(err)
	dispatch()
	must(worker("vm3").Grade(ctx, run))
	must(db.QueryRowContext(ctx, "SELECT status,score::integer,claim_attempt FROM submission_judge_runs WHERE id=$1", run).Scan(&verdict, &score, &attempt))
	if verdict != "AC" || score != 100 || attempt != 2 {
		t.Fatal("healthy node did not recover the transient failure", verdict, score, attempt)
	}
	for _, sample := range []struct{ lang, node, src, want string }{
		{"c", "vm2", "#include <stdio.h>\nint main(void){long long a,b; scanf(\"%lld%lld\",&a,&b); printf(\"%lld\\n\",a+b);}", "AC"},
		{"cpp", "vm3", "#include <iostream>\nint main(){long long a,b; std::cin>>a>>b; std::cout<<a+b;}", "AC"},
		{"cpp", "vm2", "int main(){return ; + ;}", "CE"},
		{"c", "vm3", "int main(void){return 0;}", "WA"},
		{"python3", "vm3", "def invalid(:", "CE"},
	} {
		_, run, err = teaching.SubmitProgram(ctx, db, owner, exercise, sample.lang, sample.src, 1)
		must(err)
		dispatch()
		must(worker(sample.node).Grade(ctx, run))
		var cases int
		var diagnostic string
		must(db.QueryRowContext(ctx, "SELECT status,jsonb_array_length(case_results_json),compile_output FROM submission_judge_runs WHERE id=$1", run).Scan(&verdict, &cases, &diagnostic))
		if verdict != sample.want || (verdict == "CE" && (diagnostic == "" || cases != 0)) || (verdict != "CE" && cases != 4) {
			t.Fatalf("%s on %s: %s (%d cases), %s", sample.lang, sample.node, verdict, cases, diagnostic)
		}
	}
}
