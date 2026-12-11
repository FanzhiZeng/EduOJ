package classroomapi

import (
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

func (s *Server) queryJSON(w http.ResponseWriter, r *http.Request, q string, args ...any) {
	var raw json.RawMessage
	err := s.DB.QueryRowContext(r.Context(), q, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "资源不存在或不可访问")
		return
	}
	if err != nil {
		fail(w, 503, "查询暂不可用")
		return
	}
	reply(w, 200, raw)
}
func (s *Server) courses(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY v.id),'[]') FROM (
      SELECT c.id,c.title,c.slug,c.description,c.status,COALESCE(m.role,'guest') AS role
      FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
      WHERE c.status='published' OR m.role IN ('teacher','ta') OR $2='admin'
    ) v`, u.ID, u.GlobalRole)
}
func (s *Server) course(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `WITH visible AS (
      SELECT c.*,COALESCE(m.role,'guest') role,($3='admin' OR m.role IN ('teacher','ta')) staff
      FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
      WHERE c.id=$2 AND (c.status='published' OR m.role IN ('teacher','ta') OR $3='admin')
    ) SELECT jsonb_build_object('id',c.id,'title',c.title,'status',c.status,'role',c.role,
      'lessons',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',l.id,'title',l.title,'revision',l.revision,'is_published',l.is_published,
        'content_md',CASE WHEN c.role<>'guest' OR c.staff THEN l.content_md END) ORDER BY l.id)
        FROM lessons l WHERE l.course_id=c.id AND (l.is_published OR c.staff)),'[]'),
      'exercises',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',e.id,'lesson_id',e.lesson_id,'title',e.title,
        'prompt_md',e.prompt_md,'samples',p.samples_json,'time_limit_ms',p.time_limit_ms,'memory_limit_mb',p.memory_limit_mb) ORDER BY e.id)
        FROM exercises e JOIN oj_problems p ON p.exercise_id=e.id JOIN lessons l ON l.id=e.lesson_id
        WHERE e.course_id=c.id AND (c.role<>'guest' OR c.staff) AND ((e.is_published AND l.is_published) OR c.staff)),'[]'))
      FROM visible c`, u.ID, id(r), u.GlobalRole)
}
func (s *Server) join(w http.ResponseWriter, r *http.Request, u user) {
	err := teaching.Join(r.Context(), s.DB, u.ID, id(r))
	s.action(w, err)
}
func (s *Server) publish(w http.ResponseWriter, r *http.Request, u user) {
	err := teaching.Publish(r.Context(), s.DB, u.ID, id(r))
	s.action(w, err)
}
func (s *Server) action(w http.ResponseWriter, err error) {
	if errors.Is(err, teaching.ErrForbidden) {
		fail(w, 403, "当前账号无法执行该操作")
		return
	}
	if err != nil {
		fail(w, 503, "操作暂不可用")
		return
	}
	reply(w, 200, nil)
}
func (s *Server) submit(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Language string
		Source   string `json:"source_code"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Language != "python3" {
		fail(w, 400, "本题使用 Python 3")
		return
	}
	if !teaching.ValidSource(b.Source) {
		fail(w, 400, "请输入有效的 Python 源码（最大 64 KiB）")
		return
	}
	if !s.allow(w, r, "submit:"+strconv.FormatInt(u.ID, 10), 10*time.Second, 2) {
		return
	}
	sid, run, err := teaching.Submit(r.Context(), s.DB, u.ID, id(r), b.Source)
	if errors.Is(err, teaching.ErrSource) {
		fail(w, 400, "代码不能为空，最大 64 KiB")
		return
	}
	if errors.Is(err, teaching.ErrUnavailable) {
		fail(w, 403, "请先选课并确认习题已发布")
		return
	}
	if err != nil {
		fail(w, 503, "提交暂不可用")
		return
	}
	reply(w, 201, map[string]int64{"submission_id": sid, "run_id": run})
}
func (s *Server) submission(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT jsonb_build_object('id',s.id,'exercise_id',s.exercise_id,'run_id',r.id,
      'status',r.status,'score',r.score,'judge_node',r.claimed_by,'cases',COALESCE(r.case_results_json,'[]'))
      FROM exercise_submissions s JOIN submission_judge_runs r ON r.id=s.current_run_id
      WHERE s.id=$2 AND (s.user_id=$1 OR $3='admin' OR EXISTS
        (SELECT 1 FROM course_members m WHERE m.course_id=s.course_id AND m.user_id=$1 AND m.role IN ('ta','teacher')))`,
		u.ID, id(r), u.GlobalRole)
}
func (s *Server) gradebook(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT COALESCE((SELECT jsonb_agg(to_jsonb(v) ORDER BY v.student,v.exercise_id)
      FROM (SELECT g.user_id,u.display_name AS student,g.exercise_id,e.title,g.score FROM exercise_grades g
        JOIN users u ON u.id=g.user_id JOIN exercises e ON e.id=g.exercise_id
        WHERE g.course_id=c.id AND ($3='admin' OR m.role IN ('teacher','ta') OR g.user_id=$1)) v),'[]')
      FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
      WHERE c.id=$2 AND (m.role IS NOT NULL OR $3='admin')`, u.ID, id(r), u.GlobalRole)
}

func (s *Server) saveLesson(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Title     string `json:"title"`
		Markdown  string `json:"content_md"`
		Published bool   `json:"is_published"`
		Revision  int64  `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if b.Title == "" || strings.ContainsRune(b.Title, 0) || utf8.RuneCountInString(b.Title) > 160 || strings.TrimSpace(b.Markdown) == "" || len(b.Markdown) > 128<<10 || strings.ContainsRune(b.Markdown, 0) {
		fail(w, 400, "请填写课时标题（最多 160 字符）和 Markdown 正文（最多 128 KiB）")
		return
	}
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		fail(w, 503, "课时暂不可用")
		return
	}
	defer tx.Rollback()
	var course int64
	err = tx.QueryRowContext(ctx, `SELECT c.id FROM courses c WHERE c.id=$1 AND c.status<>'archived'
      AND ($3='admin' OR EXISTS (SELECT 1 FROM course_members m WHERE m.course_id=c.id AND m.user_id=$2 AND m.role='teacher')) FOR UPDATE OF c`,
		id(r), u.ID, u.GlobalRole).Scan(&course)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 403, "需要课程教师权限")
		return
	}
	if err != nil {
		fail(w, 503, "课时暂不可用")
		return
	}
	var lesson, revision int64
	code := 200
	if r.Method == "POST" {
		code = 201
		err = tx.QueryRowContext(ctx, "INSERT INTO lessons(course_id,title,content_md,is_published) VALUES ($1,$2,$3,$4) RETURNING id,revision",
			course, b.Title, b.Markdown, b.Published).Scan(&lesson, &revision)
	} else {
		key, e := strconv.ParseInt(r.PathValue("lesson"), 10, 64)
		if e != nil || key <= 0 || b.Revision <= 0 {
			fail(w, 400, "缺少有效课时版本")
			return
		}
		err = tx.QueryRowContext(ctx, `UPDATE lessons SET title=$3,content_md=$4,is_published=$5,revision=revision+1
          WHERE course_id=$1 AND id=$2 AND revision=$6 RETURNING id,revision`,
			course, key, b.Title, b.Markdown, b.Published, b.Revision).Scan(&lesson, &revision)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "课时已变更，请刷新后核对再保存")
			return
		}
	}
	if err != nil || tx.Commit() != nil {
		fail(w, 503, "课时保存失败")
		return
	}
	reply(w, code, map[string]int64{"id": lesson, "revision": revision})
}
