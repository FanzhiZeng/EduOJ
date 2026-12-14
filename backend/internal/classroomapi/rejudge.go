package classroomapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

func (s *Server) rejudgeOne(w http.ResponseWriter, r *http.Request, u user) { s.rejudge(w, r, u, true) }
func (s *Server) rejudgeExercise(w http.ResponseWriter, r *http.Request, u user) {
	s.rejudge(w, r, u, false)
}

func (s *Server) rejudge(w http.ResponseWriter, r *http.Request, u user, single bool) {
	var b struct {
		Reason string `json:"reason"`
	}
	if !readJSON(w, r, &b, true) {
		return
	}
	b.Reason = strings.TrimSpace(b.Reason)
	if utf8.RuneCountInString(b.Reason) > 500 || strings.ContainsRune(b.Reason, 0) {
		fail(w, 400, "重判原因最多 500 字且不能包含空字符")
		return
	}
	ctx := r.Context()
	var course, sid int64
	exercise := id(r)
	q := "SELECT course_id,id FROM exercises WHERE id=$1 AND type='programming' AND course_id IS NOT NULL"
	if single {
		sid = id(r)
		q = "SELECT course_id,exercise_id FROM exercise_submissions WHERE id=$1 AND language IS NOT NULL AND course_id IS NOT NULL"
	}
	if err := s.DB.QueryRowContext(ctx, q, id(r)).Scan(&course, &exercise); err != nil {
		managementError(w, err)
		return
	}
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	// One statement snapshot pins the same configuration for the entire batch.
	// The partial unique index rolls back the whole batch if any target is busy.
	var count int
	err = tx.QueryRowContext(ctx, `WITH config AS (
 SELECT e.id,e.grading_rule_version,e.max_score,p.testcase_version,p.time_limit_ms,p.memory_limit_mb,p.checker_id,
 (SELECT count(*) FROM oj_testcases t WHERE t.exercise_id=e.id AND t.testcase_version=p.testcase_version) n
 FROM exercises e JOIN oj_problems p ON p.exercise_id=e.id WHERE e.id=$1
 ), runs AS (
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,checker_id,trigger_type,triggered_by,rejudge_reason,requested_at)
 SELECT s.id,c.testcase_version,c.grading_rule_version,c.time_limit_ms,c.memory_limit_mb,c.n,c.max_score,c.checker_id,'rejudge',$3,$4,statement_timestamp()
 FROM config c JOIN exercise_submissions s ON s.exercise_id=c.id
 WHERE s.language IS NOT NULL AND ($2::bigint=0 OR s.id=$2) AND c.n>0
 ORDER BY s.id RETURNING id
 ), jobs AS (INSERT INTO judge_jobs(run_id) SELECT id FROM runs RETURNING run_id)
 SELECT count(*) FROM jobs`, exercise, sid, u.ID, b.Reason).Scan(&count)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "one_active_judge_run" {
		fail(w, 409, "目标中有提交正在判题，请等待完成后重试。本次未创建任务。")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	if count == 0 {
		fail(w, 409, "没有可重判的提交或测试点")
		return
	}
	if err = tx.Commit(); err != nil {
		managementError(w, err)
		return
	}
	reply(w, 202, map[string]int{"queued": count})
}

const visibleProgram = ` FROM exercise_submissions s JOIN exercise_access_v14 e ON e.id=s.exercise_id JOIN courses c ON c.id=s.course_id AND c.deleted_at IS NULL
 LEFT JOIN course_members m ON m.course_id=s.course_id AND m.user_id=$1
 WHERE s.id=$2 AND s.language IS NOT NULL AND ($3='admin' OR m.role IN ('teacher','ta') OR (s.user_id=$1 AND m.role IS NOT NULL))`

func (s *Server) runs(w http.ResponseWriter, r *http.Request, u user) {
	// Record authorized cross-account review only, never the source itself.
	s.queryJSON(w, r, `WITH logged AS (
 INSERT INTO platform_events(actor_id,action,course_id,target_type,target_id)
 SELECT $1,'submission.review',s.course_id,'submission',s.id`+visibleProgram+` AND s.user_id<>$1)
 SELECT jsonb_build_object('id',s.id,'exercise_id',s.exercise_id,'language',s.language,'source_code',s.source_code,'created_at',s.created_at,
 'current_run_id',s.current_run_id,'runs',(SELECT jsonb_agg(CASE WHEN $3='admin' OR m.role IN ('teacher','ta') OR (c.learning_open AND e.effective_visible) THEN jsonb_build_object(
 'run_id',j.id,'status',j.status,'score',j.score,'judge_node',j.claimed_by,'compile_output',j.compile_output,
 'cases',COALESCE(j.case_results_json,'[]'),'testcase_version',j.testcase_version,'grading_rule_version',j.grading_rule_version,
 'time_limit_ms',j.time_limit_ms,'memory_limit_mb',j.memory_limit_mb,'max_score',j.max_score,
 'trigger_type',j.trigger_type,'requested_at',COALESCE(j.requested_at,s.created_at),'finished_at',j.finished_at,
 'triggered_by',CASE WHEN $3='admin' OR m.role IN ('teacher','ta') THEN a.username END,
 'reason',CASE WHEN $3='admin' OR m.role IN ('teacher','ta') THEN j.rejudge_reason END
 ) ELSE jsonb_build_object('run_id',j.id,'status',j.status,'score',j.score,'max_score',j.max_score,'finished_at',j.finished_at,'cases','[]'::jsonb)
 END ORDER BY j.id DESC) FROM submission_judge_runs j LEFT JOIN users a ON a.id=COALESCE(j.triggered_by,s.user_id)
 WHERE j.submission_id=s.id)) || CASE WHEN $3='admin' OR m.role IN ('teacher','ta') OR (c.learning_open AND e.effective_visible)
 THEN jsonb_build_object('template_version',s.template_version) ELSE '{}'::jsonb END`+visibleProgram, u.ID, id(r), u.GlobalRole)
}

func (s *Server) submissions(w http.ResponseWriter, r *http.Request, u user) {
	q := r.URL.Query()
	number := func(key string) (int64, error) {
		if q.Get(key) == "" {
			return 0, nil
		}
		return strconv.ParseInt(q.Get(key), 10, 64)
	}
	exercise, e1 := number("exercise")
	before, e2 := number("before")
	if e1 != nil || e2 != nil || before < 0 || exercise < 0 {
		fail(w, 400, "筛选条件无效")
		return
	}
	s.queryJSON(w, r, `SELECT COALESCE((SELECT jsonb_agg(to_jsonb(v) ORDER BY v.id DESC) FROM (
 SELECT s.id,s.exercise_id,e.title,a.username,a.display_name,s.language,s.created_at,s.is_trial,j.status,j.id AS run_id,g.score,g.max_score
 FROM exercise_submissions s JOIN exercises e ON e.id=s.exercise_id JOIN users a ON a.id=s.user_id
 JOIN submission_judge_runs g ON g.id=s.current_run_id
 JOIN LATERAL (SELECT id,status FROM submission_judge_runs WHERE submission_id=s.id ORDER BY id DESC LIMIT 1) j ON true
 WHERE s.course_id=c.id AND s.language IS NOT NULL AND ($4::bigint=0 OR s.exercise_id=$4)
 AND ($5::bigint=0 OR s.id<$5) AND ($6='' OR s.language=$6) AND ($7='' OR j.status=$7)
 AND ($8='' OR strpos(lower(a.username),lower($8))>0 OR strpos(lower(a.display_name),lower($8))>0)
 ORDER BY s.id DESC LIMIT 51) v),'[]')
 FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
 WHERE c.id=$2 AND c.deleted_at IS NULL AND ($3='admin' OR m.role IN ('teacher','ta'))`,
		u.ID, id(r), u.GlobalRole, exercise, before, q.Get("language"), q.Get("status"), strings.TrimSpace(q.Get("student")))
}
