package teaching

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var ErrSource = errors.New("source must be valid UTF-8 and 1 to 65536 bytes")
var ErrTemplateChanged = errors.New("exercise template has changed")
var ErrUnavailable = errors.New("exercise is unavailable for submission")

func ValidSource(source string) bool {
	return len(source) > 0 && len(source) <= 65536 && utf8.ValidString(source) && !strings.ContainsRune(source, 0)
}

// Submit records the source, pins the grading inputs and creates a durable delivery
// obligation. A worker can never observe a partially created submission.
func Submit(ctx context.Context, db *sql.DB, user, exercise int64, source string) (int64, int64, error) {
	return SubmitProgram(ctx, db, user, exercise, "python3", source, 0)
}

func SubmitProgram(ctx context.Context, db *sql.DB, user, exercise int64, language, source string, templateVersion int) (int64, int64, error) {
	if !ValidSource(source) {
		return 0, 0, ErrSource
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var sid, run int64
	// Serialize with course/roster writes before taking the submission snapshot.
	var locked int64
	err = tx.QueryRowContext(ctx, "SELECT c.id FROM courses c JOIN exercises e ON e.course_id=c.id WHERE e.id=$1 FOR SHARE OF c", exercise).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrUnavailable
	}
	if err != nil {
		return 0, 0, err
	}
	err = tx.QueryRowContext(ctx, `
WITH eligible AS (
 SELECT e.id,e.course_id,(u.global_role='admin' OR m.role IN ('teacher','ta')) AS trial,p.template_version,p.testcase_version,e.grading_rule_version,p.time_limit_ms,p.memory_limit_mb,e.max_score,p.checker_id,
        (SELECT count(*) FROM oj_testcases t WHERE t.exercise_id=e.id AND t.testcase_version=p.testcase_version) AS n
 FROM exercise_access_v14 e JOIN courses c ON c.id=e.course_id
 JOIN oj_problems p ON p.exercise_id=e.id
 JOIN users u ON u.id=$1
 LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=u.id
 WHERE e.id=$2 AND $4=ANY(p.allowed_languages) AND c.deleted_at IS NULL AND u.is_active AND c.archived_at IS NULL AND (u.global_role='admin' OR m.role IN ('teacher','ta') OR (m.role='student' AND c.learning_open AND e.effective_visible))
), submission AS (
 INSERT INTO exercise_submissions(course_id,exercise_id,user_id,language,source_code,template_version,is_trial)
 SELECT course_id,id,$1,$4,$3,template_version,trial FROM eligible WHERE n>0 AND ($5::integer=0 OR template_version=$5) RETURNING id
), created AS (
INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,checker_id)
SELECT s.id,e.testcase_version,e.grading_rule_version,e.time_limit_ms,e.memory_limit_mb,e.n,e.max_score,e.checker_id
FROM submission s CROSS JOIN eligible e RETURNING submission_id,id)
SELECT COALESCE(r.submission_id,0),COALESCE(r.id,0) FROM eligible e LEFT JOIN created r ON true WHERE e.n>0`, user, exercise, source, language, templateVersion).Scan(&sid, &run)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrUnavailable
	}
	if err != nil {
		return 0, 0, err
	}
	if sid == 0 {
		return 0, 0, ErrTemplateChanged
	}
	if _, err = tx.ExecContext(ctx, "UPDATE exercise_submissions SET current_run_id=$1 WHERE id=$2", run, sid); err != nil {
		return 0, 0, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO judge_jobs(run_id) VALUES ($1)", run); err != nil {
		return 0, 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, 0, err
	}
	return sid, run, nil
}

type Claim struct {
	RunID, Attempt                        int64
	Node                                  string
	CaseCount, TimeLimitMS, MemoryLimitMB int
}

func ClaimRun(ctx context.Context, db *sql.DB, run int64, node string) (Claim, bool, error) {
	c := Claim{RunID: run, Node: node}
	if node == "" {
		return c, false, errors.New("worker identity required")
	}
	err := db.QueryRowContext(ctx, `UPDATE submission_judge_runs SET
      status='Judging', claim_attempt=claim_attempt+1, claimed_by=$2,
      lease_expires_at=statement_timestamp() + interval '25 seconds' +
        CASE WHEN checker_id IS NULL THEN interval '0 seconds' ELSE interval '45 seconds' END +
        ((greatest(2*time_limit_ms,time_limit_ms+2000)::bigint+3000+CASE WHEN checker_id IS NULL THEN 0 ELSE 8000 END) * testcase_count) * interval '1 millisecond'
      WHERE id=$1 AND (status='Pending' OR (status='Judging' AND lease_expires_at<=statement_timestamp()))
      RETURNING claim_attempt,testcase_count,time_limit_ms,memory_limit_mb`, run, node).
		Scan(&c.Attempt, &c.CaseCount, &c.TimeLimitMS, &c.MemoryLimitMB)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// CaseResult contains only student-visible measurements. Test inputs, expected
// answers and the program's output never enter the public result payload.
type CaseResult struct {
	Number   int    `json:"case_no"`
	Status   string `json:"status"`
	TimeMS   int64  `json:"time_ms"`
	MemoryKB int64  `json:"memory_kb"`
}

func FinishRun(ctx context.Context, db *sql.DB, c Claim, results []CaseResult) (bool, error) {
	if len(results) != c.CaseCount || len(results) == 0 {
		return false, errors.New("incomplete case results")
	}
	passed, status := 0, "AC"
	for i, r := range results {
		if r.Number != i+1 || r.TimeMS < 0 || r.MemoryKB < 0 {
			return false, fmt.Errorf("invalid measurements for case %d", i+1)
		}
		switch r.Status {
		case "AC":
			passed++
		case "WA", "TLE", "MLE", "RE", "CE", "OLE", "SE":
			if status == "AC" || r.Status == "SE" {
				status = r.Status
			}
		default:
			return false, fmt.Errorf("unknown verdict %q", r.Status)
		}
	}
	detail, err := json.Marshal(results)
	if err != nil {
		return false, err
	}
	return finishJudging(ctx, db, c, status, passed, string(detail), "")
}

// A failed compilation precedes all test cases, so it has no per-case measurements.
func FinishPreparation(ctx context.Context, db *sql.DB, c Claim, status, diagnostic string) (bool, error) {
	if status != "CE" && status != "SE" {
		return false, errors.New("invalid preparation verdict")
	}
	return finishJudging(ctx, db, c, status, 0, "[]", diagnostic)
}

func finishJudging(ctx context.Context, db *sql.DB, c Claim, status string, passed int, detail, diagnostic string) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var run, submission int64
	err = tx.QueryRowContext(ctx, `UPDATE submission_judge_runs SET status=$4,
      score=CASE WHEN $4='SE' THEN NULL ELSE round(max_score::numeric*$5/testcase_count,2) END,
      case_results_json=$6, compile_output=$8, finished_at=statement_timestamp()
      WHERE id=$1 AND claimed_by=$2 AND claim_attempt=$3 AND status='Judging' AND testcase_count=$7 RETURNING id,submission_id`,
		c.RunID, c.Node, c.Attempt, status, passed, detail, c.CaseCount, diagnostic).Scan(&run, &submission)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// A failed infrastructure attempt is visible in history but cannot revoke a grade.
	if status != "SE" {
		if _, err = tx.ExecContext(ctx, "UPDATE exercise_submissions SET current_run_id=$1 WHERE id=$2 AND current_run_id<$1", run, submission); err != nil {
			return false, err
		}
	}
	var closed int64
	if err = tx.QueryRowContext(ctx, "UPDATE judge_jobs SET dispatch_status='done' WHERE run_id=$1 RETURNING run_id", run).Scan(&closed); err != nil {
		return false, err
	}
	err = tx.Commit()
	return err == nil, err
}
