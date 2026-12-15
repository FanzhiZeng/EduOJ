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
      SELECT c.id,c.title,c.slug,c.description,c.status,c.visibility,c.revision,(c.cover_key IS NOT NULL) AS has_cover,c.archived_at,c.learning_open,c.enrollment_mode,(c.join_code IS NOT NULL) invite_required,COALESCE(m.role,'guest') AS role
      FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
      WHERE c.deleted_at IS NULL AND ((c.archived_at IS NULL AND c.visibility='public') OR m.role IS NOT NULL OR $2='admin')
    ) v`, u.ID, u.GlobalRole)
}
func (s *Server) course(w http.ResponseWriter, r *http.Request, u user) {
	// Authorize the caller against the real roster before projecting the same
	// data an enrolled student would see. No role or session is changed.
	preview := r.URL.Query().Get("view") == "student"
	s.queryJSON(w, r, `WITH visible AS (
      SELECT c.*,CASE WHEN $4::boolean THEN 'student' ELSE COALESCE(m.role,'guest') END AS role,
        NOT $4 AND ($3='admin' OR m.role IN ('teacher','ta')) AS staff
      FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
      WHERE c.deleted_at IS NULL AND c.id=$2
        AND ((c.archived_at IS NULL AND c.visibility='public') OR m.role IS NOT NULL OR $3='admin')
        AND (NOT $4 OR $3='admin' OR m.role IN ('teacher','ta'))
    ) SELECT jsonb_build_object('id',c.id,'title',c.title,'status',c.status,'role',c.role,'visibility',c.visibility,'description',c.description,'has_cover',c.cover_key IS NOT NULL,
      'revision',c.revision,'archived_at',c.archived_at,'learning_open',c.learning_open,'enrollment_mode',c.enrollment_mode,
      'join_code',CASE WHEN c.staff THEN c.join_code END,'invite_required',c.join_code IS NOT NULL,
      'chapters',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',ch.id,'title',ch.title,'sort_order',ch.sort_order,'is_visible',ch.is_visible,'is_free_preview',ch.is_free_preview) ORDER BY ch.sort_order,ch.id)
        FROM chapters ch WHERE ch.course_id=c.id AND (c.staff OR (c.learning_open AND ch.is_visible))),'[]'),
      'lessons',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',l.id,'title',l.title,'revision',l.revision,'is_visible',l.is_visible,'effective_visible',l.effective_visible,'asset_visible',l.asset_visible,
        'chapter_id',l.chapter_id,'sort_order',l.sort_order,'is_free_preview',l.is_free_preview,'content_type',l.content_type,
        'asset_id',CASE WHEN c.staff OR (l.asset_visible AND (c.role='student' OR l.preview_enabled)) THEN l.primary_asset_id END,
        'filename',CASE WHEN c.staff OR (l.asset_visible AND (c.role='student' OR l.preview_enabled)) THEN (SELECT a.original_filename FROM courseware_assets a WHERE a.id=l.primary_asset_id) END,
        'content_md',CASE WHEN c.staff OR (l.asset_visible AND (c.role='student' OR l.preview_enabled)) THEN l.content_md END) ORDER BY l.sort_order,l.id)
        FROM lesson_access_v14 l WHERE l.course_id=c.id AND ((c.learning_open AND l.effective_visible) OR c.staff)),'[]'),
      'choices',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',e.id,'lesson_id',e.lesson_id,'title',e.title,'source_id',CASE WHEN c.staff THEN e.source_id END,'source_revision',CASE WHEN c.staff THEN e.source_revision END,
        'type',e.type,'prompt_md',e.prompt_md,'max_score',e.max_score,'revision',e.grading_rule_version,
        'is_visible',e.is_visible,'effective_visible',e.effective_visible,'purpose',e.purpose,'options',e.choice_config->'options','partial_credit',e.choice_config->'partial_credit')
        || CASE WHEN c.staff THEN e.choice_config ELSE '{}'::jsonb END ORDER BY e.id)
        FROM course_exercises_v18 e WHERE e.course_id=c.id AND e.type<>'programming'
        AND (c.staff OR (c.role='student' AND c.learning_open AND e.effective_visible))), '[]'),
      'exercises',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',e.id,'lesson_id',e.lesson_id,'title',e.title,'source_id',CASE WHEN c.staff THEN e.source_id END,'source_revision',CASE WHEN c.staff THEN e.source_revision END,
        'prompt_md',e.prompt_md,'is_visible',e.is_visible,'effective_visible',e.effective_visible,'purpose',e.purpose,'max_score',e.max_score,'revision',e.grading_rule_version,'samples',coalesce(e.source_samples,p.samples_json),'languages',p.allowed_languages,'template_version',p.template_version,
        'testcase_version',CASE WHEN c.staff THEN p.testcase_version END,
        'case_count',CASE WHEN c.staff THEN (SELECT count(*) FROM oj_testcases t WHERE t.exercise_id=e.id AND t.testcase_version=p.testcase_version) END,
        'starter_codes',COALESCE(e.source_templates,(SELECT jsonb_object_agg(t.language,t.starter_code) FROM oj_problem_templates t WHERE t.exercise_id=e.id AND (c.staff OR t.language=ANY(p.allowed_languages))),'{}'::jsonb),'time_limit_ms',p.time_limit_ms,'memory_limit_mb',p.memory_limit_mb) ORDER BY e.id)
        FROM course_exercises_v18 e JOIN oj_problems p ON p.exercise_id=e.id
        WHERE e.course_id=c.id AND (c.role<>'guest' OR c.staff) AND ((c.learning_open AND e.effective_visible) OR c.staff)),'[]'))
      FROM visible c`, u.ID, id(r), u.GlobalRole, preview)
}
func (s *Server) join(w http.ResponseWriter, r *http.Request, u user) {
	err := teaching.Join(r.Context(), s.DB, u.ID, id(r))
	s.action(w, err)
}
func (s *Server) publish(w http.ResponseWriter, r *http.Request, u user) {
	fail(w, http.StatusGone, "整课发布已停用，请单独设置学习入口和内容可见性")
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
		Language        string
		Source          string `json:"source_code"`
		Answer          *[]int `json:"answer"`
		Revision        int    `json:"revision"`
		TemplateVersion int    `json:"template_version"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Answer != nil {
		if b.Source != "" || b.Language != "" {
			fail(w, 400, "选择题只接受选项")
			return
		}
		if !s.allow(w, r, "choice:"+strconv.FormatInt(u.ID, 10), time.Minute, 30) {
			return
		}
		s.answerChoice(w, r, u, *b.Answer, b.Revision)
		return
	}
	if !supportedLanguage(b.Language) {
		fail(w, 400, "请选择 C、C++ 或 Python 3")
		return
	}
	if !teaching.ValidSource(b.Source) {
		fail(w, 400, "请输入有效的源码（最大 64 KiB）")
		return
	}
	if !s.allow(w, r, "submit:"+strconv.FormatInt(u.ID, 10), 10*time.Second, 2) {
		return
	}
	sid, run, err := teaching.SubmitProgram(r.Context(), s.DB, u.ID, id(r), b.Language, b.Source, b.TemplateVersion)
	if errors.Is(err, teaching.ErrTemplateChanged) {
		fail(w, 409, "题目模板已更新，请刷新后确认草稿再提交")
		return
	}
	if errors.Is(err, teaching.ErrSource) {
		fail(w, 400, "代码不能为空，最大 64 KiB")
		return
	}
	if errors.Is(err, teaching.ErrUnavailable) {
		fail(w, 403, "请确认已选课、学习入口已开放、习题可见且语言仍可用，刷新后重试")
		return
	}
	if err != nil {
		fail(w, 503, "提交暂不可用")
		return
	}
	reply(w, 201, map[string]int64{"submission_id": sid, "run_id": run})
}

// A visible course is never sufficient for history. Always check ownership
// or current staff membership before deciding whether to include the details.
func (s *Server) submission(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT jsonb_build_object('id',s.id,'exercise_id',e.id,'created_at',s.created_at)
 || CASE WHEN s.choice_result IS NOT NULL THEN
      CASE WHEN access.full_access THEN s.choice_result ELSE `+choiceSummary+` END
    ELSE jsonb_build_object('language',s.language,'source_code',s.source_code,'run_id',r.id,
      'status',r.status,'score',r.score,'max_score',r.max_score,'finished_at',r.finished_at)
    || CASE WHEN access.full_access THEN jsonb_build_object('judge_node',r.claimed_by,'compile_output',r.compile_output,
      'cases',COALESCE((SELECT jsonb_agg(item || jsonb_strip_nulls(jsonb_build_object('note',NULLIF(t.note,''))) ORDER BY ord)
          FROM jsonb_array_elements(r.case_results_json) WITH ORDINALITY AS results(item,ord)
          LEFT JOIN oj_testcases t ON t.exercise_id=s.exercise_id AND t.testcase_version=r.testcase_version AND t.case_no=(item->>'case_no')::int),'[]'))
      ELSE '{"cases":[]}'::jsonb END END
    FROM exercise_submissions s LEFT JOIN submission_judge_runs r ON r.id=s.current_run_id
    JOIN exercise_access_v14 e ON e.id=s.exercise_id JOIN courses c ON c.id=s.course_id
    LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
    CROSS JOIN LATERAL (SELECT ($3='admin' OR m.role IN ('ta','teacher') OR (c.learning_open AND e.effective_visible)) AS full_access) access
    WHERE s.id=$2 AND c.deleted_at IS NULL AND ($3='admin' OR m.role IN ('teacher','ta') OR (m.role='student' AND s.user_id=$1))`,
		u.ID, id(r), u.GlobalRole)
}

func (s *Server) mySubmissions(w http.ResponseWriter, r *http.Request, u user) {
	var before int64
	if r.URL.Query().Has("before") {
		n, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		if err != nil || n <= 0 {
			fail(w, 400, "无效的历史游标")
			return
		}
		before = n
	}
	s.queryJSON(w, r, `SELECT COALESCE((SELECT jsonb_agg(to_jsonb(v) ORDER BY id DESC) FROM (
 SELECT s.id,s.exercise_id,s.created_at,s.language,s.is_trial,
 CASE WHEN c.learning_open AND e.effective_visible OR m.role IN ('ta','teacher') OR $3='admin' THEN e.title END AS title,
 coalesce(s.choice_result->>'status',j.status) AS status,
 coalesce(s.choice_result->'score',to_jsonb(j.score)) AS score,
 coalesce(s.choice_result->'max_score',to_jsonb(j.max_score)) AS max_score
 FROM exercise_submissions s JOIN exercise_access_v14 e ON e.id=s.exercise_id
 LEFT JOIN submission_judge_runs j ON j.id=s.current_run_id
 WHERE s.course_id=c.id AND s.user_id=$1 AND ($4::bigint=0 OR s.id<$4) ORDER BY s.id DESC LIMIT 20
 ) v),'[]') FROM courses c LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$1
 WHERE c.id=$2 AND c.deleted_at IS NULL AND (m.role IS NOT NULL OR $3='admin')`, u.ID, id(r), u.GlobalRole, before)
}

func (s *Server) saveLesson(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Title          string `json:"title"`
		Markdown       string `json:"content_md"`
		Visible        bool   `json:"is_visible"`
		Material       bool   `json:"asset_visible"`
		CourseRevision int64  `json:"course_revision"`
		Revision       int64  `json:"revision"`
		Kind           string `json:"content_type"`
		Asset          *int64 `json:"asset_id"`
		Preview        bool   `json:"is_free_preview"`
		Chapter        *int64 `json:"chapter_id"`
		DefaultChapter bool   `json:"create_default_chapter"`
		Order          int    `json:"sort_order"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Kind == "" {
		b.Kind = "markdown"
	}
	textLesson := b.Kind == "markdown" || b.Kind == "slide_md"
	if !textLesson && b.Kind != "docx" && b.Kind != "slide_pdf" && b.Kind != "slide_pptx" {
		fail(w, 400, "课件格式无效")
		return
	}
	if textLesson != (b.Asset == nil) {
		fail(w, 400, "文件课时需选择对应课件")
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if b.Title == "" || strings.ContainsRune(b.Title, 0) || utf8.RuneCountInString(b.Title) > 160 || (textLesson && strings.TrimSpace(b.Markdown) == "") || len(b.Markdown) > 128<<10 || strings.ContainsRune(b.Markdown, 0) {
		fail(w, 400, "请填写课时标题（最多 160 字符）和 Markdown 正文（最多 128 KiB）")
		return
	}
	ctx := r.Context()
	course := id(r)
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	if b.Asset != nil {
		var ok bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM courseware_assets WHERE course_id=$1 AND id=$2 AND content_type=$3)", course, b.Asset, b.Kind).Scan(&ok)
		if err != nil {
			managementError(w, err)
			return
		}
		if !ok {
			fail(w, 400, "请选择本课程内的同类型课件")
			return
		}
	}
	// The quick-create path runs under the same course lock and transaction
	// as the lesson. Old clients and historic ungrouped lessons remain supported.
	if b.DefaultChapter {
		if r.Method != "POST" || b.Chapter != nil || b.CourseRevision < 1 {
			fail(w, 400, "只能在没有章节时直接新增课时")
			return
		}
		var first int64
		err = tx.QueryRowContext(ctx, `INSERT INTO chapters(course_id,title,sort_order,is_visible,is_free_preview)
    SELECT c.id,'默认章节',10,false,false FROM courses c
    WHERE c.id=$1 AND c.revision=$2 AND NOT EXISTS (SELECT 1 FROM chapters WHERE course_id=c.id)
    RETURNING id`, course, b.CourseRevision).Scan(&first)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "课程已有更新，请刷新后选择目标章节")
			return
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE courses SET revision=revision+1 WHERE id=$1", course)
		}
		if err == nil {
			err = recordEvent(ctx, tx, u.ID, "chapter.create", course, "chapter", first)
		}
		if err != nil {
			managementError(w, err)
			return
		}
		b.Chapter = &first
	} else if b.Chapter != nil {
		var ok bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM chapters WHERE course_id=$1 AND id=$2)", course, b.Chapter).Scan(&ok)
		if err != nil {
			managementError(w, err)
			return
		}
		if !ok {
			fail(w, 400, "请选择本课程的章节")
			return
		}
	}
	var lesson, revision int64
	code := 200
	if r.Method == "POST" {
		code = 201
		err = tx.QueryRowContext(ctx, "INSERT INTO lessons(course_id,title,content_md,is_published,content_type,primary_asset_id,is_free_preview,chapter_id,sort_order,is_visible,asset_visible) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$4,$10) RETURNING id,revision",
			course, b.Title, b.Markdown, b.Visible, b.Kind, b.Asset, b.Preview, b.Chapter, b.Order, b.Material).Scan(&lesson, &revision)
	} else {
		key, e := strconv.ParseInt(r.PathValue("lesson"), 10, 64)
		if e != nil || key <= 0 || b.Revision <= 0 {
			fail(w, 400, "缺少有效课时版本")
			return
		}
		change, ok := checkLessonChange(w, r, tx, course, key, b.CourseRevision, b.Chapter, b.Asset, b.Visible, b.Material, b.Preview)
		if !ok {
			return
		}
		err = tx.QueryRowContext(ctx, `UPDATE lessons SET title=$3,content_md=$4,is_published=$5,is_visible=$5,asset_visible=$12,revision=revision+1,content_type=$7,primary_asset_id=$8,is_free_preview=$9,chapter_id=$10,sort_order=$11
          WHERE course_id=$1 AND id=$2 AND revision=$6 RETURNING id,revision`,
			course, key, b.Title, b.Markdown, b.Visible, b.Revision, b.Kind, b.Asset, b.Preview, b.Chapter, b.Order, b.Material).Scan(&lesson, &revision)
		if err == nil {
			if change == nil {
				err = recordEvent(ctx, tx, u.ID, "lesson.edit", course, "lesson", lesson)
			} else {
				err = change.record(ctx, tx, u.ID)
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "课时已变更，请刷新后核对再保存")
			return
		}
	}
	if err == nil && r.Method == "POST" {
		err = recordEvent(ctx, tx, u.ID, "lesson.create", course, "lesson", lesson)
	}
	courseRev, err := commitContent(ctx, tx, course, err)
	if err != nil {
		fail(w, 503, "课时保存失败")
		return
	}
	reply(w, code, map[string]int64{"id": lesson, "revision": revision, "course_revision": courseRev})
}
