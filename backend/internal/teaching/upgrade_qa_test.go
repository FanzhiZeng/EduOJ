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
	"sync"
	"testing"
	"time"

	"eduoj.local/backend/internal/teaching/demo"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestBatch1UpgradeEdgeCasesAndScalingQA(t *testing.T) {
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

	db, err := sql.Open("pgx", "postgresql:///eduoj_upgrade_qa?host="+dir+"&user=eduoj_test")
	must(err)
	defer db.Close()

	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		must(err)
	}
	check := func(q string, args ...any) {
		t.Helper()
		var ok bool
		must(db.QueryRowContext(ctx, q, args...).Scan(&ok))
		if !ok {
			t.Fatalf("failed check: %s", q)
		}
	}

	// Install immutable 001-010 migrations.
	exec("CREATE TABLE eduoj_migrations(name text PRIMARY KEY, sha256 text NOT NULL)")
	names, err := fs.Glob(scripts, "migrations/*.sql")
	must(err)
	if len(names) < 12 {
		t.Fatalf("expected at least 12 migrations, got %d", len(names))
	}
	for _, name := range names[:10] {
		data, err := scripts.ReadFile(name)
		must(err)
		exec(string(data))
		exec("INSERT INTO eduoj_migrations VALUES ($1,$2)", name, fmt.Sprintf("%x", sha256.Sum256(data)))
	}

	// Seed users:
	// 1=admin, 2=multi (teacher in A, student in B), 3=former_ta (student in A with past testcase/rejudge activity),
	// 4=clean_stu (student in A), 5=demo_owner
	exec(`INSERT INTO users(username,email,display_name,password_hash,global_role) VALUES
 ('qa_admin','a@qa.invalid','Admin','disabled','admin'),
 ('qa_multi','m@qa.invalid','Multi','disabled','user'),
 ('qa_former_ta','f@qa.invalid','FormerTA','disabled','user'),
 ('qa_stu','s@qa.invalid','CleanStu','disabled','user'),
 ('qa_demo','d@qa.invalid','DemoOwner','disabled','user')`)

	// Seed courses:
	// 1=courseA (published public), 2=courseB (published public),
	// 3=clean_priv_draft (draft private no code -> should NOT enter course_upgrade_review),
	// 4=coded_priv_draft (draft private with code -> MUST enter course_upgrade_review & clear code)
	exec(`INSERT INTO courses(slug,title,created_by,status,visibility,join_code) VALUES
 ('qa-a','Course A',1,'published','public',NULL),
 ('qa-b','Course B',1,'published','public',NULL),
 ('qa-priv-clean','Priv Draft Clean',1,'draft','private',NULL),
 ('qa-priv-coded','Priv Draft Coded',1,'draft','private','PRIV1234');
 INSERT INTO course_members VALUES
  (1,2,'teacher'),(1,3,'student'),(1,4,'student'),
  (2,1,'teacher'),(2,2,'student');
 INSERT INTO lessons(course_id,title,content_md,is_published) VALUES
  (1,'L1','# A',true),(2,'L2','# B',true);
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published) VALUES
  (1,1,'ProgA','',100,true),(2,2,'ProgB','',100,true);
 INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb) VALUES (1,1000,128),(2,1000,128);
 INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes) VALUES
  (1,1,1,'1.in','1.out',1,1),(1,1,2,'2.in','2.out',1,1),(1,1,3,'3.in','3.out',1,1),(2,1,1,'1.in','1.out',1,1);
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published,type,choice_config) VALUES
  (1,1,'ChoiceA','',5,true,'multiple_choice','{"options":["A","B"],"correct":[0,1],"partial_credit":true,"explanation_md":""}');
 -- Past staff activity ONLY in Course A for user 2 (asset) and user 3 (testcase toggle)
 INSERT INTO courseware_assets(course_id,uploader_id,original_filename,storage_key,content_type,size_bytes,sha256)
  VALUES (1,2,'a.pdf','qa-key-1','slide_pdf',10,repeat('a',64));
 INSERT INTO testcase_visibility_changes(testcase_id,actor_id,is_public)
  VALUES ((SELECT id FROM oj_testcases WHERE exercise_id=1 AND case_no=1),3,true)`)

	// 1. Seed valid submissions:
	// - Sub 1: user 4 (clean_stu) initial SE only (MUST be allowed by CheckUpgrade and have NO grade row!)
	// - Sub 2: user 4 (clean_stu) valid CE (MUST score 0 cents, passed=false)
	// - Sub 3: user 4 (clean_stu) 1/3 AC WA on ProgA (for exact scaling tests)
	// - Sub 4: user 2 (multi) in Course A (staff_now -> is_trial IS NULL)
	// - Sub 5: user 2 (multi) in Course B (clean student -> is_trial=false, NO cross-course false positive!)
	// - Sub 6: user 3 (former_ta) in Course A (past_staff_activity -> is_trial IS NULL)
	// - Sub 7: user 4 (clean_stu) partial 2.5/5 on ChoiceA
	// - Sub 8: user 1 (admin) correct 5/5 on ChoiceA (is_trial=true)
	exec(`INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code) VALUES
 (1,1,4,'python3','print(1)'),
 (1,1,4,'c','bad'),
 (1,1,4,'python3','print(2)'),
 (1,1,2,'python3','print(3)'),
 (2,2,2,'python3','print(4)'),
 (1,1,3,'python3','print(5)');
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at) VALUES
 (1,1,1,1000,128,3,100,'SE',NULL,NULL,now()),
 (2,1,1,1000,128,3,100,'CE',0,'[]'::jsonb,now()),
 (3,1,1,1000,128,3,100,'WA',33.33,'[{"case_no":1,"status":"AC"},{"case_no":2,"status":"WA"},{"case_no":3,"status":"WA"}]'::jsonb,now()),
 (4,1,1,1000,128,3,100,'AC',100,'[{"case_no":1,"status":"AC"},{"case_no":2,"status":"AC"},{"case_no":3,"status":"AC"}]'::jsonb,now()),
 (5,1,1,1000,128,1,100,'AC',100,'[{"case_no":1,"status":"AC"}]'::jsonb,now()),
 (6,1,1,1000,128,3,100,'AC',100,'[{"case_no":1,"status":"AC"},{"case_no":2,"status":"AC"},{"case_no":3,"status":"AC"}]'::jsonb,now());
 UPDATE exercise_submissions SET current_run_id=id WHERE id<=6;
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result) VALUES
 (1,3,4,'{"score":2.5,"max_score":5,"status":"partial"}'),
 (1,3,1,'{"score":5,"max_score":5,"status":"correct"}')`)

	// Baseline must pass preflight cleanly (including initial-only SE submission #1).
	var out bytes.Buffer
	must(CheckUpgrade(ctx, db, &out))
	if out.Len() != 0 {
		t.Fatalf("expected clean preflight with initial SE, got: %s", out.String())
	}

	// 2. Inject and verify each preflight anomaly reason that TestUpgradeFrom010 did not cover.
	assertPreflightReason := func(setup, restore, wantReason string) {
		t.Helper()
		exec(setup)
		defer exec(restore)
		out.Reset()
		err := CheckUpgrade(ctx, db, &out)
		if err == nil || !strings.Contains(out.String(), `"`+wantReason+`"`) {
			t.Fatalf("want preflight reason %q, err=%v output=%s", wantReason, err, out.String())
		}
	}

	// missing_current_run
	assertPreflightReason(
		"UPDATE exercise_submissions SET current_run_id=NULL WHERE id=1",
		"UPDATE exercise_submissions SET current_run_id=1 WHERE id=1",
		"missing_current_run",
	)
	// run_on_choice
	assertPreflightReason(
		"INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status) VALUES (7,1,1,1000,128,1,5,'Pending')",
		"DELETE FROM submission_judge_runs WHERE submission_id=7",
		"run_on_choice",
	)
	// unexpected_score on SE run
	assertPreflightReason(
		"UPDATE submission_judge_runs SET score=10 WHERE id=1",
		"UPDATE submission_judge_runs SET score=NULL WHERE id=1",
		"unexpected_score",
	)
	// invalid_compile_score (CE with non-empty cases)
	assertPreflightReason(
		`UPDATE submission_judge_runs SET case_results_json='[{"case_no":1,"status":"WA"}]'::jsonb WHERE id=2`,
		`UPDATE submission_judge_runs SET case_results_json='[]'::jsonb WHERE id=2`,
		"invalid_compile_score",
	)
	// case_count_mismatch
	assertPreflightReason(
		`UPDATE submission_judge_runs SET case_results_json='[{"case_no":1,"status":"AC"}]'::jsonb WHERE id=3`,
		`UPDATE submission_judge_runs SET case_results_json='[{"case_no":1,"status":"AC"},{"case_no":2,"status":"WA"},{"case_no":3,"status":"WA"}]'::jsonb WHERE id=3`,
		"case_count_mismatch",
	)
	// invalid_case_results (swapped case_no order)
	assertPreflightReason(
		`UPDATE submission_judge_runs SET case_results_json='[{"case_no":2,"status":"AC"},{"case_no":1,"status":"WA"},{"case_no":3,"status":"WA"}]'::jsonb WHERE id=3`,
		`UPDATE submission_judge_runs SET case_results_json='[{"case_no":1,"status":"AC"},{"case_no":2,"status":"WA"},{"case_no":3,"status":"WA"}]'::jsonb WHERE id=3`,
		"invalid_case_results",
	)
	// verdict_mismatch (status=WA when all cases AC)
	assertPreflightReason(
		`UPDATE submission_judge_runs SET status='WA' WHERE id=5`,
		`UPDATE submission_judge_runs SET status='AC' WHERE id=5`,
		"verdict_mismatch",
	)

	assertPreflightReason(
		`INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,status,score,case_results_json,finished_at)
 VALUES(3,1,1,1000,128,1,100,'AC',100,'[{"case_no":1,"status":"AC"}]',now())`,
		"DELETE FROM submission_judge_runs WHERE submission_id=3 AND status='AC'",
		"stale_current_run",
	)
	exec(`INSERT INTO lessons(course_id,title,content_md,is_published) VALUES(1,'Hidden','',false);
 INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,is_published) VALUES
 (1,1,'never-visible','',10,false),(1,3,'parent-hidden','',10,true),(1,1,'published','',10,true)`)
	// 3. Apply all pending migrations and verify the review gate.
	must(Migrate(ctx, db))
	must(Migrate(ctx, db)) // idempotent second call

	check("SELECT count(*)=2 FROM exercises WHERE id IN (4,5) AND purpose='practice'")
	check("SELECT purpose='graded' FROM exercises WHERE id=6")
	exec("UPDATE exercise_submissions SET is_trial=NULL WHERE id=5")
	check("SELECT reason='unknown_trial_flag' FROM upgrade_review_v14 WHERE submission_id=5")
	exec("UPDATE courses SET deleted_at=now(),enrollment_mode='manual' WHERE id=2")
	check("SELECT NOT EXISTS(SELECT 1 FROM upgrade_review_v14 WHERE course_id=2)")
	exec("UPDATE courses SET deleted_at=NULL,enrollment_mode='self' WHERE id=2; UPDATE exercise_submissions SET is_trial=false WHERE id=5")

	// Course 3 (private draft without join_code) should NOT clutter course_upgrade_review;
	// Course 4 (private draft with PRIV1234) MUST be recorded with had_code=true and join_code cleared.
	check("SELECT count(*)=1 AND min(course_id)=4 AND bool_and(had_code AND reason='draft_kept_private') FROM course_upgrade_review")
	check("SELECT visibility='private' AND enrollment_mode='manual' AND join_code IS NULL AND NOT learning_open FROM courses WHERE id=4")

	// Cross-course evidence isolation:
	// user 2's Course A sub (#4) -> staff_now (is_trial NULL);
	// user 2's Course B sub (#5) -> clean student (is_trial=false, NOT in submission_upgrade_review)!
	// user 3's Course A sub (#6) -> past_staff_activity (is_trial NULL).
	check("SELECT is_trial IS NULL FROM exercise_submissions WHERE id=4")
	check("SELECT is_trial=false FROM exercise_submissions WHERE id=5")
	check("SELECT is_trial IS NULL FROM exercise_submissions WHERE id=6")
	check("SELECT is_trial=true FROM exercise_submissions WHERE id=8")
	check("SELECT count(*)=2 FROM submission_upgrade_review")
	check("SELECT reason='staff_now' FROM submission_upgrade_review WHERE submission_id=4")
	check("SELECT reason='past_staff_activity' FROM submission_upgrade_review WHERE submission_id=6")
	check("SELECT NOT EXISTS(SELECT 1 FROM submission_upgrade_review WHERE submission_id=5)")

	// Review report must NOT leak the cleared draft invite code PRIV1234.
	var reviewOut bytes.Buffer
	if err := ReviewUpgrade(ctx, db, &reviewOut); err == nil || strings.Contains(reviewOut.String(), "PRIV1234") {
		t.Fatalf("expected non-empty redacted review report, err=%v out=%s", err, reviewOut.String())
	}

	// Setting reviewed_at WITHOUT filling is_trial MUST NOT clear submission #6 from upgrade_review_v14!
	exec("UPDATE submission_upgrade_review SET reviewed_at=now() WHERE submission_id=6")
	check("SELECT EXISTS(SELECT 1 FROM upgrade_review_v14 WHERE submission_id=6)")
	// Once is_trial is explicitly resolved, submission #6 leaves upgrade_review_v14 and enters exercise_grades_v14.
	exec("UPDATE exercise_submissions SET is_trial=false WHERE id=6")
	check("SELECT NOT EXISTS(SELECT 1 FROM upgrade_review_v14 WHERE submission_id=6)")
	check("SELECT score_cents=10000 AND passed AND NOT is_trial FROM exercise_grades_v14 WHERE course_id=1 AND exercise_id=1 AND user_id=3")

	// 4. Verify initial-only SE produces NO row in submission_scores_v14, while CE produces 0 cents.
	check("SELECT NOT EXISTS(SELECT 1 FROM submission_scores_v14 WHERE submission_id=1)")
	check("SELECT score_cents=0 AND NOT passed FROM submission_scores_v14 WHERE submission_id=2")

	// 5. Verify exact rescaling on 1/3 programming WA (Sub 3) and odd-max choice partial 2.5/5 (Sub 7).
	// Sub 3: 1/3 AC on max_score=100 -> 3333 cents; change max_score=1 -> 33 cents; max_score=3 -> 100 cents (still NOT passed!).
	check("SELECT score_cents=3333 AND NOT passed FROM exercise_grades_v14 WHERE course_id=1 AND exercise_id=1 AND user_id=4 AND NOT is_trial")
	exec("UPDATE exercises SET max_score=1 WHERE id=1")
	check("SELECT score_cents=33 AND NOT passed FROM exercise_grades_v14 WHERE course_id=1 AND exercise_id=1 AND user_id=4 AND NOT is_trial")
	exec("UPDATE exercises SET max_score=3 WHERE id=1")
	check("SELECT score_cents=100 AND NOT passed FROM exercise_grades_v14 WHERE course_id=1 AND exercise_id=1 AND user_id=4 AND NOT is_trial")

	// Sub 7 (student 2.5/5 partial) vs Sub 8 (admin 5/5 trial) stay strictly separated by is_trial!
	exec("UPDATE exercises SET max_score=3 WHERE id=3")
	check("SELECT score_cents=150 AND NOT passed FROM exercise_grades_v14 WHERE course_id=1 AND exercise_id=3 AND user_id=4 AND NOT is_trial")
	check("SELECT score_cents=300 AND passed FROM exercise_grades_v14 WHERE course_id=1 AND exercise_id=3 AND user_id=1 AND is_trial")

	// 6. Demo reinstall on archived eduoj-guide must NOT insert rev 2 choices or overwrite edits.
	must(demo.Install(ctx, db, "qa_demo"))
	exec(`UPDATE courses SET status='archived',archived_at=now(),enrollment_mode='manual',join_code=NULL WHERE slug='eduoj-guide';
 DELETE FROM demo_course_revisions WHERE slug='eduoj-guide' AND revision=2;
 DELETE FROM exercises WHERE course_id=(SELECT id FROM courses WHERE slug='eduoj-guide')`)
	must(demo.Install(ctx, db, "qa_demo"))
	check("SELECT count(*)=0 FROM exercises WHERE course_id=(SELECT id FROM courses WHERE slug='eduoj-guide')")

	// 7. Concurrent CheckUpgrade stays snapshot-consistent while SubmitProgram + FinishRun executes.
	exec("UPDATE exercises SET max_score=100 WHERE id=2")
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	start := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			var buf bytes.Buffer
			if err := CheckUpgrade(ctx, db, &buf); err != nil {
				errCh <- fmt.Errorf("concurrent CheckUpgrade failed: %w (%s)", err, buf.String())
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		_, runID, err := Submit(ctx, db, 2, 2, "print(1)")
		if err != nil {
			errCh <- err
			return
		}
		claim, ok, err := ClaimRun(ctx, db, runID, "qa-node")
		if err != nil || !ok {
			errCh <- fmt.Errorf("claim failed: ok=%v err=%v", ok, err)
			return
		}
		if _, err := FinishRun(ctx, db, claim, []CaseResult{{Number: 1, Status: "AC"}}); err != nil {
			errCh <- err
		}
	}()
	close(start)
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatal(e)
	}
}
