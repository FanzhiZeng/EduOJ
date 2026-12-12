package teaching

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestUpgradeFrom010(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("run infra/ansible/test-m2a.sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", "postgresql:///eduoj_upgrade_test?host="+dir+"&user=eduoj_test")
	must(err)
	defer db.Close()
	exec := func(s string, args ...any) { t.Helper(); _, err := db.ExecContext(ctx, s, args...); must(err) }
	check := func(q string) {
		t.Helper()
		var ok bool
		must(db.QueryRowContext(ctx, q).Scan(&ok))
		if !ok {
			t.Fatalf("failed check: %s", q)
		}
	}
	// Install only the ten immutable old scripts and their actual checksums.
	exec("CREATE TABLE eduoj_migrations(name text PRIMARY KEY,sha256 text NOT NULL)")
	names, err := fs.Glob(scripts, "migrations/*.sql")
	must(err)
	for _, name := range names[:10] {
		data, err := scripts.ReadFile(name)
		must(err)
		exec(string(data))
		exec("INSERT INTO eduoj_migrations VALUES ($1,$2)", name, fmt.Sprintf("%x", sha256.Sum256(data)))
	}
	exec(`INSERT INTO users(username,email,display_name,password_hash,global_role)
 SELECT 'account'||i,'t'||i||'@example.invalid','u'||i,'disabled',CASE WHEN i=1 THEN 'admin' ELSE 'user' END
 FROM generate_series(1,5) i;
 INSERT INTO courses(slug,title,created_by,status,visibility,join_code) VALUES
 ('old','x',1,'published','public',NULL),
 ('coded','x',1,'published','public','CODE1234'),
 ('internal','x',1,'published','private','ABCD1234'),
 ('manual','x',1,'published','private',NULL),
 ('draft','x',1,'draft','public','HIDE1234'),
 ('archive','x',1,'archived','private',NULL),
 ('removed','x',1,'archived','public',NULL);
 UPDATE courses SET deleted_at=now() WHERE id=7;
 INSERT INTO course_members VALUES (1,2,'teacher'),(1,3,'student'),(1,4,'student');
 INSERT INTO chapters(course_id,title) VALUES (1,'week 1');
 INSERT INTO lessons(course_id,chapter_id,title,content_md,is_published,is_free_preview)
 VALUES(1,1,'one','old content',true,true),(1,NULL,'two','draft',false,false);
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published)
 VALUES (1,1,'sum','',100,true);
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published,type,choice_config)
 VALUES (1,1,'quiz','',50,true,'multiple_choice','{}'),(1,2,'hidden','',5,false,'single_choice','{}');
 INSERT INTO courseware_assets(course_id,uploader_id,original_filename,storage_key,content_type,size_bytes,sha256)
 VALUES(1,4,'old.pdf','file','slide_pdf',1,repeat('0',64));
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code)
 VALUES(1,1,3,'python3','private-source');
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
 SELECT 1,1,1,1000,128,201,1,'WA',1.00,jsonb_agg(jsonb_build_object('case_no',n,'status',CASE WHEN n=201 THEN 'WA' ELSE 'AC' END) ORDER BY n),now() FROM generate_series(1,201) n;
 UPDATE exercise_submissions SET current_run_id=1 WHERE id=1;
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result) VALUES
 (1,2,3,'{"score":50,"max_score":100,"status":"partial"}'),
 (1,2,3,'{"score":45,"max_score":45,"status":"correct"}');
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result)
 SELECT 1,2,i,'{"score":50,"max_score":50,"status":"correct"}'::jsonb FROM generate_series(1,5) i WHERE i<>3;
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result) VALUES
 (1,2,3,'{"score":"secret-invalid","max_score":0,"status":"partial"}'),
 (1,2,3,'{"score":2.5}'),
 (1,2,3,'{"score":6,"max_score":5,"status":"correct"}'),
 (1,2,3,'{"score":0,"max_score":0,"status":"incorrect"}')`)
	var out bytes.Buffer
	if CheckUpgrade(ctx, db, &out) == nil || strings.Contains(out.String(), "secret-invalid") || strings.Contains(out.String(), "private-source") || bytes.Count(out.Bytes(), []byte("\n")) != 4 {
		t.Fatalf("expected four redacted diagnostics: %s", out.String())
	}
	if err = Migrate(ctx, db); err == nil || !strings.Contains(err.Error(), "upgrade blocked") {
		t.Fatalf("expected migration to stop, got %v", err)
	}
	check("SELECT count(*)=10 AND to_regclass('audit_logs') IS NULL FROM eduoj_migrations")
	exec("DELETE FROM exercise_submissions WHERE id>=8")
	exec(`INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result) VALUES
 (1,3,3,'{"score":4,"max_score":5,"status":"partial"}');
 UPDATE submission_judge_runs SET score=0.50 WHERE id=1`)
	out.Reset()
	if CheckUpgrade(ctx, db, &out) == nil || !strings.Contains(out.String(), "case_score_mismatch") || !strings.Contains(out.String(), "choice_verdict_mismatch") {
		t.Fatal(out.String())
	}
	exec(`UPDATE exercise_submissions SET choice_result='{"score":2.5,"max_score":5,"status":"partial"}' WHERE exercise_id=3;
 UPDATE submission_judge_runs SET score=1 WHERE id=1;
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,finished_at)
 VALUES(1,1,1,1000,128,1,100,'SE',now());
 UPDATE exercise_submissions SET current_run_id=2 WHERE id=1`)
	out.Reset()
	if CheckUpgrade(ctx, db, &out) == nil || !strings.Contains(out.String(), "lost_effective_run") {
		t.Fatal(out.String())
	}
	exec("UPDATE exercise_submissions SET current_run_id=1 WHERE id=1")
	exec("UPDATE submission_judge_runs SET case_results_json='{}' WHERE id=1")
	out.Reset()
	if CheckUpgrade(ctx, db, &out) == nil || !strings.Contains(out.String(), "missing_case_results") {
		t.Fatal("malformed cases not rejected")
	}
	exec(`UPDATE submission_judge_runs SET case_results_json=(SELECT jsonb_agg(jsonb_build_object('case_no',n,'status',CASE WHEN n=201 THEN 'WA' ELSE 'AC' END) ORDER BY n) FROM generate_series(1,201) n) WHERE id=1`)
	out.Reset()
	must(CheckUpgrade(ctx, db, &out))
	if out.Len() != 0 {
		t.Fatal("unexpected diagnostics")
	}
	must(Migrate(ctx, db))
	must(Migrate(ctx, db))
	must(CheckUpgrade(ctx, db, &out))
	check(`SELECT array_agg(enrollment_mode ORDER BY id)=ARRAY['self','invite','invite','manual','manual','manual','manual'] FROM courses`)
	check("SELECT bool_and(learning_open=(id<=4)) FROM courses")
	check("SELECT visibility='private' AND join_code IS NULL FROM courses WHERE id=5")
	check("SELECT count(*)=2 FROM course_upgrade_review")
	check("SELECT count(*)=6 FROM upgrade_review_v14")
	var report bytes.Buffer
	if err := ReviewUpgrade(ctx, db, &report); err == nil || bytes.Count(report.Bytes(), []byte("\n")) != 6 || strings.Contains(report.String(), "HIDE1234") || strings.Contains(report.String(), "private-source") {
		t.Fatal("review report must contain only safe metadata", err)
	}
	check("SELECT exercise_id=3 FROM upgrade_review_v14 WHERE reason='hidden_with_submissions'")
	check("SELECT archived_at IS NOT NULL AND NOT learning_open FROM courses WHERE id=6")
	check("SELECT deleted_at IS NOT NULL AND archived_at IS NULL FROM courses WHERE id=7")
	check("SELECT is_visible AND is_free_preview AND asset_visible FROM lessons WHERE id=1")
	check("SELECT NOT is_visible FROM lessons WHERE id=2")
	check("SELECT bool_and(is_visible=is_published AND purpose='graded') FROM exercises")
	check("SELECT bool_and(is_visible) FROM chapters")
	check("SELECT count(*)=3 AND count(DISTINCT reason)=3 FROM submission_upgrade_review")
	check("SELECT bool_and(is_trial) FROM exercise_submissions WHERE user_id=1")
	check("SELECT count(*)=3 FROM exercise_submissions WHERE is_trial IS NULL")
	check("SELECT score_cents=9950 AND NOT passed AND NOT is_trial FROM exercise_grades_v14 WHERE exercise_id=1")
	check("SELECT score_cents=5000 AND passed FROM exercise_grades_v14 WHERE exercise_id=2 AND user_id=3")
	exec("UPDATE exercises SET max_score=200 WHERE id=2")
	check("SELECT score_cents=20000 FROM exercise_grades_v14 WHERE exercise_id=2 AND user_id=3")
	check("SELECT score=1 AND max_score=1 FROM submission_judge_runs WHERE id=1")
	// Two submissions with different pinned maxima: 80/100 loses to 45/50.
	exec(`INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published)
 VALUES(1,1,'scale','',50,true)`)
	for i, passed := range []int{8, 9} {
		var sid, run int64
		must(db.QueryRowContext(ctx, `INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,is_trial)
 VALUES(1,4,3,'python3','pass',false) RETURNING id`).Scan(&sid))
		must(db.QueryRowContext(ctx, `INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score)
 VALUES($1,1,1,1000,128,10,$2) RETURNING id`, sid, 100-50*i).Scan(&run))
		exec("UPDATE exercise_submissions SET current_run_id=$1 WHERE id=$2", run, sid)
		exec("INSERT INTO judge_jobs(run_id) VALUES ($1)", run)
		claim, ok, err := ClaimRun(ctx, db, run, "batch1")
		must(err)
		if !ok {
			t.Fatal("no claim")
		}
		cases := make([]CaseResult, 10)
		for k := range cases {
			cases[k] = CaseResult{Number: k + 1, Status: "AC"}
			if k >= passed {
				cases[k].Status = "WA"
			}
		}
		wrote, err := FinishRun(ctx, db, claim, cases)
		must(err)
		if !wrote {
			t.Fatal("result rejected")
		}
	}
	check("SELECT score_cents=4500 AND NOT passed FROM exercise_grades_v14 WHERE exercise_id=4")
	exec("UPDATE exercises SET max_score=200 WHERE id=4")
	check("SELECT score_cents=18000 AND NOT passed FROM exercise_grades_v14 WHERE exercise_id=4")
	check("SELECT sum(score)=125 FROM submission_judge_runs WHERE claimed_by='batch1'")
	check("SELECT count(*)=2 FROM judge_jobs WHERE dispatch_status='done'")
	must(CheckUpgrade(ctx, db, &out))
	exec(`INSERT INTO courses(slug,title,created_by) VALUES('new','new',1);
 INSERT INTO chapters(course_id,title) VALUES(8,'new');
 INSERT INTO lessons(course_id,title,content_md) VALUES(8,'new','');
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score) VALUES(8,3,'new','',10)`)
	check("SELECT visibility='private' AND enrollment_mode='manual' AND NOT learning_open FROM courses WHERE id=8")
	check("SELECT NOT is_visible AND NOT asset_visible FROM lessons WHERE course_id=8")
	check("SELECT NOT is_visible FROM chapters WHERE course_id=8")
	check("SELECT NOT is_visible AND purpose='practice' FROM exercises WHERE course_id=8")
	for _, q := range []string{
		"UPDATE courses SET enrollment_mode='self' WHERE id=8",
		"UPDATE submission_judge_runs SET score=2 WHERE id=1",
		"UPDATE submission_judge_runs SET score=0.5 WHERE id=1",
		`UPDATE exercise_submissions SET choice_result='{"score":4,"max_score":5,"status":"correct"}' WHERE id=2`,
		"UPDATE submission_judge_runs SET case_results_json='[]' WHERE id=1",
		`UPDATE exercise_submissions SET choice_result='{"score":0,"max_score":0,"status":"incorrect"}' WHERE id=2`,
		`UPDATE exercise_submissions SET choice_result='{"score":"x","max_score":5,"status":"incorrect"}' WHERE id=2`,
	} {
		if _, err = db.ExecContext(ctx, q); err == nil {
			t.Fatalf("accepted invalid write: %s", q)
		}
	}
}
