package teaching_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"eduoj.local/backend/internal/teaching"
	"eduoj.local/backend/internal/teaching/demo"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

// The harness creates private Unix sockets and a fresh database for every invocation.
func TestClassroomWorkflow(t *testing.T) {
	socketDir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if socketDir == "" {
		t.Skip("run bash infra/ansible/test-m2a.sh to start isolated PostgreSQL and Redis")
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_m2a_test?host="+socketDir+"&user=eduoj_test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: socketDir + "/redis.sock", MaxRetries: -1})
	defer cache.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) { t.Helper(); _, err := db.ExecContext(ctx, q, args...); must(err) }
	number := func(q string, args ...any) int64 {
		t.Helper()
		var n int64
		must(db.QueryRowContext(ctx, q, args...).Scan(&n))
		return n
	}
	must(teaching.Migrate(ctx, db))
	must(teaching.Migrate(ctx, db))
	exec("INSERT INTO users(username,email,display_name,password_hash) VALUES ('teacher','t@example.invalid','T','disabled'),('student','s@example.invalid','S','disabled')")
	student := number("SELECT id FROM users WHERE username='student'")
	must(demo.Install(ctx, db, "teacher"))
	if number("SELECT count(*) FROM courses WHERE visibility='private' AND enrollment_mode='manual' AND NOT learning_open AND join_code IS NULL") != 2 ||
		number("SELECT count(*) FROM exercises WHERE NOT is_visible AND purpose='practice'") != 3 {
		t.Fatal("demo course defaults")
	}
	exec("UPDATE courses SET visibility='public',enrollment_mode='self',learning_open=true WHERE slug='eduoj-guide'")
	exec("UPDATE exercises SET is_visible=true,purpose='graded',max_score=25 WHERE course_id=(SELECT id FROM courses WHERE slug='eduoj-guide')")
	exec("UPDATE lessons SET is_visible=true,asset_visible=true WHERE course_id=(SELECT id FROM courses WHERE slug='eduoj-guide')")
	exec("UPDATE lessons SET title='教师编辑过的课时' WHERE course_id=(SELECT id FROM courses WHERE slug='eduoj-guide')")
	must(demo.Install(ctx, db, "teacher"))
	if number("SELECT count(*) FROM courses") != 2 || number("SELECT count(*) FROM lessons WHERE title='教师编辑过的课时'") != 1 {
		t.Fatal("reinstall changed the course catalog")
	}
	if number(`SELECT count(*) FROM exercises e JOIN courses c ON c.id=e.course_id JOIN lessons l ON l.id=e.lesson_id
 WHERE c.slug='eduoj-guide' AND c.visibility='public' AND c.enrollment_mode='self' AND c.learning_open AND l.is_visible AND l.asset_visible AND e.is_visible AND e.purpose='graded' AND e.max_score=25`) != 2 {
		t.Fatal("reinstall overwrote teaching settings")
	}
	course := number("SELECT id FROM courses WHERE slug='python-intro'")
	exercise := number("SELECT id FROM exercises WHERE course_id=$1", course)
	if !errors.Is(teaching.Join(ctx, db, student, course), teaching.ErrForbidden) {
		t.Fatal("unpublished course is visible")
	}
	exec("UPDATE courses SET visibility='public',enrollment_mode='self' WHERE id=$1", course)
	exec("UPDATE courses SET status='published',learning_open=true WHERE id=$1", course)
	exec("UPDATE lessons SET is_published=true,is_visible=true,asset_visible=true WHERE course_id=$1", course)
	exec("UPDATE exercises SET is_published=true,is_visible=true WHERE id=$1", exercise)
	_, _, err = teaching.Submit(ctx, db, student, exercise, "print(5)")
	if !errors.Is(err, teaching.ErrUnavailable) {
		t.Fatal("nonmember could submit", err)
	}
	must(teaching.Join(ctx, db, student, course))
	if number("SELECT count(*) FROM oj_testcases WHERE is_public OR note<>''") != 0 {
		t.Fatal("testcase defaults")
	}
	sid, run, err := teaching.Submit(ctx, db, student, exercise, "a=int(input())\nb=int(input())\nprint(a+b)")
	must(err)
	if number("SELECT current_run_id FROM exercise_submissions WHERE id=$1", sid) != run {
		t.Fatal("submission/run mismatch")
	}
	if number("SELECT count(*) FROM judge_jobs WHERE run_id=$1 AND dispatch_status='pending'", run) != 1 {
		t.Fatal("outbox missing")
	}

	offline := redis.NewClient(&redis.Options{Network: "unix", Addr: socketDir + "/offline.sock", MaxRetries: -1})
	_, err = teaching.DispatchOne(ctx, db, offline)
	offline.Close()
	if err == nil {
		t.Fatal("offline publish reported success")
	}
	ready := func() { exec("UPDATE judge_jobs SET next_retry_at=now()-interval '1 second' WHERE run_id=$1", run) }
	dispatch := func() {
		t.Helper()
		sent, err := teaching.DispatchOne(ctx, db, cache)
		must(err)
		if !sent {
			t.Fatal("run was not dispatched")
		}
	}
	pop := func() {
		t.Helper()
		id, ok, err := teaching.NextRun(ctx, cache)
		must(err)
		if !ok || id != run {
			t.Fatal("missing run", id, ok)
		}
	}
	ready()
	dispatch()
	ready()
	dispatch()
	pop()
	_, ok, err := teaching.NextRun(ctx, cache)
	must(err)
	if ok {
		t.Fatal("duplicate queued message")
	}
	// Simulate an interrupted worker after dequeue but before its first database claim.
	ready()
	dispatch()
	pop()
	first, ok, err := teaching.ClaimRun(ctx, db, run, "vm2")
	must(err)
	if !ok || first.Attempt != 1 {
		t.Fatal("wrong initial claim")
	}
	_, ok, err = teaching.ClaimRun(ctx, db, run, "vm3")
	must(err)
	if ok {
		t.Fatal("early takeover")
	}
	// Move only the persisted deadline; no wall-clock sleep is needed.
	exec("UPDATE submission_judge_runs SET lease_expires_at=now()-interval '1 second' WHERE id=$1", run)
	ready()
	dispatch()
	pop()
	second, ok, err := teaching.ClaimRun(ctx, db, run, "vm3")
	must(err)
	if !ok || second.Attempt != 2 {
		t.Fatal("takeover failed")
	}
	results := []teaching.CaseResult{{Number: 1, Status: "AC"}, {Number: 2, Status: "AC"}, {Number: 3, Status: "AC"}, {Number: 4, Status: "AC"}}
	ok, err = teaching.FinishRun(ctx, db, first, results)
	must(err)
	if ok {
		t.Fatal("old worker wrote or closed job")
	}
	if number("SELECT count(*) FROM judge_jobs WHERE run_id=$1 AND dispatch_status='done'", run) != 0 {
		t.Fatal("stale worker closed job")
	}
	ok, err = teaching.FinishRun(ctx, db, second, results)
	must(err)
	if !ok {
		t.Fatal("new worker failed to finish")
	}
	results[0].Status = "WA"
	ok, err = teaching.FinishRun(ctx, db, first, results)
	must(err)
	if ok {
		t.Fatal("late worker overwrote grade")
	}
	ok, err = teaching.FinishRun(ctx, db, second, results)
	must(err)
	if ok {
		t.Fatal("duplicate finish accepted")
	}
	if number("SELECT count(*) FROM exercise_grades WHERE score=100 AND user_id=$1", student) != 1 {
		t.Fatal("incorrect gradebook")
	}
	if number("SELECT count(*) FROM judge_jobs WHERE run_id=$1 AND dispatch_status='done'", run) != 1 {
		t.Fatal("unclosed job")
	}
	_, run2, err := teaching.Submit(ctx, db, student, exercise, "print(0)")
	must(err)
	c, ok, err := teaching.ClaimRun(ctx, db, run2, "vm2")
	must(err)
	if !ok {
		t.Fatal("second submission not claimed")
	}
	ok, err = teaching.FinishRun(ctx, db, c, results)
	must(err)
	if !ok || number("SELECT score::integer FROM submission_judge_runs WHERE id=$1", run2) != 75 {
		t.Fatal("partial grading failed")
	}
	if number("SELECT score::integer FROM exercise_grades WHERE user_id=$1", student) != 100 {
		t.Fatal("best grade was lost")
	}
}
