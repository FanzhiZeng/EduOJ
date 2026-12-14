package classroomapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"eduoj.local/backend/internal/teaching"
)

// A grant permits reading the statement and pinning a revision. Only
// the author can edit, see the original files or run an author trial.
const bankAccess = ` e.bank_owner_id IS NOT NULL AND (e.bank_owner_id=$1 OR EXISTS
 (SELECT 1 FROM bank_grants g WHERE g.exercise_id=e.id AND g.user_id=$1 AND g.revoked_at IS NULL)) `

func (s *Server) bankList(w http.ResponseWriter, r *http.Request, u user) {
	f := r.URL.Query()
	page, ok := pageNumber(f, "page", 1, 2147483647)
	q, kind, scope := strings.TrimSpace(f.Get("q")), f.Get("type"), f.Get("scope")
	if !ok || !singleValues(f, "q", "type", "scope") || !utf8.ValidString(q) || strings.ContainsRune(q, 0) || utf8.RuneCountInString(q) > 160 ||
		(kind != "" && kind != "programming" && kind != "single_choice" && kind != "multiple_choice") ||
		(scope != "" && scope != "mine" && scope != "shared") {
		fail(w, 400, "请检查题库筛选条件")
		return
	}
	s.queryJSON(w, r, `WITH matches AS (
 SELECT e.id,e.title,e.type,e.max_score,e.bank_revision,e.bank_updated_at,a.username AS owner,
 e.bank_owner_id=$1 AS mine,e.type<>'programming' OR EXISTS(SELECT 1 FROM oj_testcases t
 WHERE t.exercise_id=e.id AND t.testcase_version=p.testcase_version) AS ready
 FROM exercises e JOIN users a ON a.id=e.bank_owner_id LEFT JOIN oj_problems p ON p.exercise_id=e.id
 WHERE `+bankAccess+` AND ($2='' OR strpos(lower(e.title),lower($2))>0 OR e.id::text=$2 OR strpos(lower(a.username),lower($2))>0)
 AND ($3='' OR e.type=$3) AND ($4='' OR ($4='mine')=(e.bank_owner_id=$1))
 ), bounds AS (SELECT count(*) AS total,least($5::bigint,greatest(1,(count(*)+19)/20)) AS page FROM matches)
 SELECT jsonb_build_object('total',total,'page',page,'items',coalesce((SELECT jsonb_agg(to_jsonb(v) ORDER BY bank_updated_at DESC,id DESC)
 FROM (SELECT * FROM matches ORDER BY bank_updated_at DESC,id DESC LIMIT 20 OFFSET (SELECT (page-1)*20 FROM bounds)) v),'[]'::jsonb)) FROM bounds`,
		u.ID, q, kind, scope, page)
}

func (s *Server) bankDetail(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT jsonb_build_object('id',e.id,'type',e.type,'title',e.title,'prompt_md',e.prompt_md,
 'max_score',e.max_score,'revision',e.grading_rule_version,'bank_revision',e.bank_revision,
 'ready',e.type<>'programming' OR EXISTS(SELECT 1 FROM oj_testcases t WHERE t.exercise_id=e.id AND t.testcase_version=p.testcase_version),
 'mine',e.bank_owner_id=$1,'owner',a.username,'options',e.choice_config->'options',
 'time_limit_ms',p.time_limit_ms,'memory_limit_mb',p.memory_limit_mb,'samples',p.samples_json,'languages',p.allowed_languages)
 ||CASE WHEN e.bank_owner_id=$1 THEN coalesce(e.choice_config,'{}'::jsonb)||jsonb_build_object(
 'checker_code',(SELECT code FROM checker_sources WHERE id=p.checker_id),'grants',coalesce((SELECT jsonb_agg(u.username ORDER BY u.username) FROM bank_grants g JOIN users u ON u.id=g.user_id WHERE g.exercise_id=e.id AND g.revoked_at IS NULL),'[]'::jsonb),
 'template_version',p.template_version,'testcase_version',p.testcase_version,'case_count',
 (SELECT count(*) FROM oj_testcases t WHERE t.exercise_id=e.id AND t.testcase_version=p.testcase_version),
 'starter_codes',coalesce((SELECT jsonb_object_agg(language,starter_code) FROM oj_problem_templates WHERE exercise_id=e.id),'{}'::jsonb))
 ELSE '{}'::jsonb END
 FROM exercises e JOIN users a ON a.id=e.bank_owner_id LEFT JOIN oj_problems p ON p.exercise_id=e.id
 WHERE `+bankAccess+` AND e.id=$2`, u.ID, id(r))
}

func bankTx(ctx context.Context, db *sql.DB, u user, key int64) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	var owner int64
	if key == 0 {
		err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id=$1 AND is_active FOR SHARE", u.ID).Scan(&owner)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT bank_owner_id FROM exercises e JOIN users u ON u.id=e.bank_owner_id AND u.is_active
   WHERE e.id=$1 AND e.bank_owner_id=$2 FOR UPDATE OF e`, key, u.ID).Scan(&owner)
	}
	if err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil, teaching.ErrForbidden
		}
		return nil, err
	}
	return tx, nil
}

func (s *Server) bankShare(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Username string `json:"username"`
		Allow    *bool  `json:"allow"`
	}
	if !read(w, r, &b) {
		return
	}
	name := strings.ToLower(strings.TrimSpace(b.Username))
	if !usernameRE.MatchString(name) || b.Allow == nil || id(r) <= 0 || name == u.Username {
		fail(w, 400, "请输入其他用户的登录名")
		return
	}
	ctx := r.Context()
	tx, err := bankTx(ctx, s.DB, u, id(r))
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var target int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE username=$1 AND (is_active OR NOT $2::boolean)", name, *b.Allow).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "找不到可授权的用户")
		return
	}
	if err == nil {
		if *b.Allow {
			_, err = tx.ExecContext(ctx, "INSERT INTO bank_grants(exercise_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING", id(r), target)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE bank_grants SET revoked_at=now() WHERE exercise_id=$1 AND user_id=$2 AND revoked_at IS NULL", id(r), target)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, nil)
}

func (s *Server) saveBankChoice(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		choiceConfig
		Title    string `json:"title"`
		Prompt   string `json:"prompt_md"`
		Kind     string `json:"type"`
		Max      int    `json:"max_score"`
		Revision int    `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	editing := r.Method == "PUT"
	if (b.Kind != "single_choice" && b.Kind != "multiple_choice") || !validTitle(b.Title) || !validChoiceText(b.Prompt, 32000) || strings.TrimSpace(b.Prompt) == "" || !b.valid(b.Kind) || b.Max < 1 || b.Max > 100000 ||
		(editing && (id(r) < 1 || b.Revision < 1)) || (!editing && b.Revision != 0) {
		fail(w, 400, "请核对题面、选项、正确答案和分值")
		return
	}
	ctx := r.Context()
	tx, err := bankTx(ctx, s.DB, u, id(r))
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	conf, _ := json.Marshal(b.choiceConfig)
	var key, rev int64
	action, code := "exercise.create", 201
	if !editing {
		err = tx.QueryRowContext(ctx, `INSERT INTO exercises(bank_owner_id,type,title,prompt_md,choice_config,max_score)
  VALUES($1,$2,$3,$4,$5,$6) RETURNING id,grading_rule_version`, u.ID, b.Kind, b.Title, b.Prompt, conf, b.Max).Scan(&key, &rev)
	} else {
		action, code = "exercise.edit", 200
		err = tx.QueryRowContext(ctx, `UPDATE exercises SET type=$2,title=$3,prompt_md=$4,choice_config=$5,max_score=$6,
    grading_rule_version=grading_rule_version+1,bank_revision=bank_revision+1,bank_updated_at=now()
    WHERE id=$1 AND type=$2 AND grading_rule_version=$7 AND bank_owner_id=$8
    RETURNING id,grading_rule_version`, id(r), b.Kind, b.Title, b.Prompt, conf, b.Max, b.Revision, u.ID).Scan(&key, &rev)
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "题目已变更，请刷新题库")
		return
	}
	if err == nil {
		err = recordEvent(ctx, tx, u.ID, action, 0, "exercise", key)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, code, map[string]int64{"id": key, "revision": rev})
}

// Materialize a revision once, then bind the course to its ID. The per-course
// testcase entries hold ACLs and immutable NFS references, never file contents.
func (s *Server) linkProblem(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Source         int64 `json:"source_id"`
		Lesson         int64 `json:"lesson_id"`
		Revision       int64 `json:"bank_revision"`
		CourseRevision int64 `json:"course_revision"`
		Replace        int64 `json:"exercise_id"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Source < 1 || b.Lesson < 1 || b.CourseRevision < 1 || b.Revision < 1 || b.Replace < 0 {
		fail(w, 400, "请选择题库版本与课时")
		return
	}
	ctx, course := r.Context(), id(r)
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var current int64
	if err = tx.QueryRowContext(ctx, `SELECT c.revision FROM courses c JOIN lessons l ON l.course_id=c.id WHERE c.id=$1 AND l.id=$2`, course, b.Lesson).Scan(&current); err != nil {
		managementError(w, err)
		return
	}
	if current != b.CourseRevision {
		fail(w, 409, "课程已更新，请刷新后重试")
		return
	}
	// Serialize with grants, uploads and edits, then read authorization afresh.
	if err = tx.QueryRowContext(ctx, "SELECT id FROM exercises WHERE id=$1 AND bank_owner_id IS NOT NULL FOR UPDATE", b.Source).Scan(&current); err != nil {
		managementError(w, err)
		return
	}
	var kind string
	var rev int64
	err = tx.QueryRowContext(ctx, "SELECT type,bank_revision FROM exercises e WHERE "+bankAccess+" AND e.id=$2", u.ID, b.Source).Scan(&kind, &rev)
	if err != nil {
		managementError(w, err)
		return
	}
	if rev != b.Revision {
		fail(w, 409, "题库版本已变更，请重新选题")
		return
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO bank_versions(source_id,revision,title,prompt_md,type,choice_config,samples_json,starter_codes,testcase_version,time_limit_ms,memory_limit_mb,allowed_languages,checker_id)
 SELECT e.id,e.bank_revision,e.title,e.prompt_md,e.type,e.choice_config,p.samples_json,
 coalesce((SELECT jsonb_object_agg(t.language,t.starter_code) FROM oj_problem_templates t WHERE t.exercise_id=e.id AND t.language=ANY(p.allowed_languages)),'{}'::jsonb),
 p.testcase_version,p.time_limit_ms,p.memory_limit_mb,p.allowed_languages,p.checker_id
 FROM exercises e LEFT JOIN oj_problems p ON p.exercise_id=e.id WHERE e.id=$1
 ON CONFLICT(source_id,revision) DO NOTHING`, b.Source)
	if err != nil {
		managementError(w, err)
		return
	}
	var version, key int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM bank_versions WHERE source_id=$1 AND revision=$2", b.Source, rev).Scan(&version); err != nil {
		managementError(w, err)
		return
	}
	action := "exercise.create"
	if b.Replace == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,type,choice_config,bank_version_id)
   SELECT $1,$2,title,'',max_score,type,CASE WHEN type<>'programming' THEN '{}'::jsonb END,$3 FROM exercises WHERE id=$4 RETURNING id`, course, b.Lesson, version, b.Source).Scan(&key)
	} else {
		action = "exercise.edit"
		// Only update an existing reference to this same source. Scores and
		// student-facing visibility belong to the course, not the bank.
		err = tx.QueryRowContext(ctx, `UPDATE exercises e SET title=v.title,bank_version_id=v.id,grading_rule_version=e.grading_rule_version+1
   FROM bank_versions old,bank_versions v WHERE e.id=$1 AND e.course_id=$2 AND e.lesson_id=$3
   AND old.id=e.bank_version_id AND old.source_id=v.source_id AND old.revision<v.revision
   AND v.id=$4 AND e.type=v.type RETURNING e.id`, b.Replace, course, b.Lesson, version).Scan(&key)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "当前课程题目不匹配或已是最新版本")
			return
		}
	}
	if err != nil {
		managementError(w, err)
		return
	}
	if kind == "programming" {
		var localVersion int
		err = tx.QueryRowContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb,allowed_languages,checker_id)
    SELECT $1,time_limit_ms,memory_limit_mb,allowed_languages,checker_id FROM bank_versions WHERE id=$2
    ON CONFLICT (exercise_id) DO UPDATE SET time_limit_ms=excluded.time_limit_ms,memory_limit_mb=excluded.memory_limit_mb,
    allowed_languages=excluded.allowed_languages,checker_id=excluded.checker_id,template_version=oj_problems.template_version+1,testcase_version=oj_problems.testcase_version+1
    RETURNING testcase_version`, key, version).Scan(&localVersion)
		if err != nil {
			managementError(w, err)
			return
		}
		var n int
		err = tx.QueryRowContext(ctx, `WITH linked AS (
   INSERT INTO oj_testcases(exercise_id,testcase_version,case_no,input_rel_path,output_rel_path,input_bytes,output_bytes,is_public,note,source_testcase_id)
   SELECT $1,$2,t.case_no,t.input_rel_path,t.output_rel_path,t.input_bytes,t.output_bytes,t.is_public,t.note,t.id
   FROM bank_versions v JOIN oj_testcases t ON t.exercise_id=v.source_id AND t.testcase_version=v.testcase_version WHERE v.id=$3 RETURNING id)
   SELECT count(*) FROM linked`, key, localVersion, version).Scan(&n)
		if err != nil {
			managementError(w, err)
			return
		}
		if n == 0 {
			fail(w, 409, "原题还没有测试数据")
			return
		}
	}
	if err = recordEvent(ctx, tx, u.ID, action, course, "exercise", key); err == nil {
		err = tx.QueryRowContext(ctx, "UPDATE courses SET revision=revision+1 WHERE id=$1 RETURNING revision", course).Scan(&current)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 201, map[string]int64{"id": key, "course_revision": current, "bank_revision": rev})
}

func problemTx(ctx context.Context, db *sql.DB, u user, course, exercise int64) (*sql.Tx, error) {
	if course != 0 {
		return staffTransaction(ctx, db, u, course, true)
	}
	if exercise < 1 {
		return nil, teaching.ErrForbidden
	}
	return bankTx(ctx, db, u, exercise)
}

func touchBank(ctx context.Context, tx *sql.Tx, key int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE exercises SET bank_revision=bank_revision+1,bank_updated_at=now() WHERE id=$1 AND bank_owner_id IS NOT NULL", key)
	return err
}

// Bank trials use the existing queue and worker, but no course membership,
// grade or student-facing submission is created.
func (s *Server) bankTrial(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Source   string `json:"source_code"`
		Language string `json:"language"`
		Template int    `json:"template_version"`
		Cases    int    `json:"testcase_version"`
		Revision int    `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	if id(r) < 1 || !teaching.ValidSource(b.Source) || !supportedLanguage(b.Language) {
		fail(w, 400, "请检查语言和参考解（最多 64 KiB）")
		return
	}
	if !s.allow(w, r, "submit:"+strconv.FormatInt(u.ID, 10), 10*time.Second, 2) {
		return
	}
	ctx := r.Context()
	tx, err := bankTx(ctx, s.DB, u, id(r))
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var sid, run int64
	err = tx.QueryRowContext(ctx, `WITH config AS (
  SELECT e.id,e.max_score,e.grading_rule_version,p.template_version,p.testcase_version,p.time_limit_ms,p.memory_limit_mb,p.checker_id,
   (SELECT count(*) FROM oj_testcases WHERE exercise_id=e.id AND testcase_version=p.testcase_version) n
  FROM exercises e JOIN oj_problems p ON p.exercise_id=e.id
  WHERE e.id=$1 AND e.bank_owner_id=$2 AND $3=ANY(p.allowed_languages) AND p.template_version=$5
    AND p.testcase_version=$6 AND e.grading_rule_version=$7
 ), sub AS (
  INSERT INTO exercise_submissions(exercise_id,user_id,language,source_code,template_version,is_trial)
  SELECT id,$2,$3,$4,template_version,true FROM config WHERE n>0 RETURNING id
 )
 INSERT INTO submission_judge_runs(submission_id,testcase_version,grading_rule_version,time_limit_ms,memory_limit_mb,testcase_count,max_score,checker_id)
 SELECT sub.id,c.testcase_version,c.grading_rule_version,c.time_limit_ms,c.memory_limit_mb,c.n,c.max_score,c.checker_id FROM sub CROSS JOIN config c RETURNING submission_id,id`,
		id(r), u.ID, b.Language, b.Source, b.Template, b.Cases, b.Revision).Scan(&sid, &run)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "题目版本已变化或没有测试点，请刷新题库")
		return
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE exercise_submissions SET current_run_id=$2 WHERE id=$1", sid, run)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO judge_jobs(run_id) VALUES($1)", run)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 201, map[string]int64{"submission_id": sid, "run_id": run})
}

func (s *Server) readBankTrial(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT jsonb_build_object('id',s.id,'status',r.status,'score',r.score,'judge_node',r.claimed_by,
 'compile_output',r.compile_output,'cases',coalesce(r.case_results_json,'[]'::jsonb))
 FROM exercise_submissions s JOIN exercises e ON e.id=s.exercise_id JOIN submission_judge_runs r ON r.id=s.current_run_id
 WHERE s.id=$1 AND s.course_id IS NULL AND s.is_trial AND s.user_id=$2 AND e.bank_owner_id=$2`, id(r), u.ID)
}
