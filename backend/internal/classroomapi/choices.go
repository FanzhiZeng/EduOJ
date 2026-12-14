package classroomapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type choiceConfig struct {
	Options     []string `json:"options"`
	Correct     []int    `json:"correct"`
	Explanation string   `json:"explanation_md"`
	Partial     bool     `json:"partial_credit"`
}

func validSelection(keys []int, options int) bool {
	if len(keys) == 0 || len(keys) > options {
		return false
	}
	slices.Sort(keys)
	for i, key := range keys {
		if key < 0 || key >= options || (i > 0 && keys[i-1] == key) {
			return false
		}
	}
	return true
}

func validChoiceText(s string, max int) bool {
	return !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= max
}

func (c choiceConfig) valid(kind string) bool {
	if len(c.Options) < 2 || len(c.Options) > 26 || !validChoiceText(c.Explanation, 16000) || !validSelection(c.Correct, len(c.Options)) {
		return false
	}
	for _, opt := range c.Options {
		if strings.TrimSpace(opt) == "" || !validChoiceText(opt, 2000) {
			return false
		}
	}
	switch kind {
	case "single_choice":
		return len(c.Correct) == 1 && !c.Partial
	case "multiple_choice":
		return len(c.Correct) >= 2
	}
	return false
}

func (s *Server) saveChoice(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		choiceConfig
		Kind           string `json:"type"`
		Title          string `json:"title"`
		Prompt         string `json:"prompt_md"`
		Lesson         int64  `json:"lesson_id"`
		Max            int    `json:"max_score"`
		Visible        bool   `json:"is_visible"`
		CourseRevision int64  `json:"course_revision"`
		Revision       int    `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if !validTitle(b.Title) || strings.TrimSpace(b.Prompt) == "" || !validChoiceText(b.Prompt, 32000) || b.Max < 1 || b.Max > 100000 || !b.valid(b.Kind) {
		fail(w, 400, "请检查题干、选项、正确答案和满分值")
		return
	}
	ctx := r.Context()
	course := id(r)
	editing := r.Method == http.MethodPut
	if editing {
		err := s.DB.QueryRowContext(ctx, "SELECT course_id FROM exercises WHERE id=$1 AND type<>'programming' AND bank_version_id IS NULL AND course_id IS NOT NULL", id(r)).Scan(&course)
		if err != nil {
			managementError(w, err)
			return
		}
	}
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var owned bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM lessons WHERE id=$1 AND course_id=$2)", b.Lesson, course).Scan(&owned)
	if err != nil {
		managementError(w, err)
		return
	}
	if !owned {
		fail(w, 400, "请选择本课程的课时")
		return
	}
	config, err := json.Marshal(b.choiceConfig)
	if err != nil {
		managementError(w, err)
		return
	}
	var exercise int64
	var version int
	if editing {
		var locked, changed, needsPreview bool
		err = tx.QueryRowContext(ctx, `SELECT purpose='graded' AND max_score<>$3,lesson_id<>$4 OR is_visible<>$5,
 max_score<>$3 AND EXISTS(SELECT 1 FROM exercise_submissions WHERE exercise_id=$1)
 FROM exercises WHERE id=$1 AND course_id=$2`, id(r), course, b.Max, b.Lesson, b.Visible).Scan(&locked, &changed, &needsPreview)
		if err != nil {
			managementError(w, err)
			return
		}
		if locked {
			fail(w, 403, "计分作业满分只能在计分方案中修改")
			return
		}
		if needsPreview {
			fail(w, 409, "该题已有提交，请在成绩簿的计分方案中预览后修改满分")
			return
		}
		var change *contentChange
		if changed {
			var ok bool
			change, ok = beginChange(w, r, tx, course, b.CourseRevision, "exercise", id(r))
			if !ok {
				return
			}
		}
		err = tx.QueryRowContext(ctx, `UPDATE exercises SET lesson_id=$2,title=$3,prompt_md=$4,max_score=$5,type=$6,choice_config=$7,
   is_published=$8,is_visible=$8,grading_rule_version=grading_rule_version+1 WHERE id=$1 AND grading_rule_version=$9
   RETURNING id,grading_rule_version`, id(r), b.Lesson, b.Title, b.Prompt, b.Max, b.Kind, config, b.Visible, b.Revision).Scan(&exercise, &version)
		if err == nil {
			if change == nil {
				err = recordEvent(ctx, tx, u.ID, "exercise.edit", course, "exercise", exercise)
			} else {
				err = change.record(ctx, tx, u.ID)
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "题目已更新，请重新载入后编辑")
			return
		}
	} else {
		err = tx.QueryRowContext(ctx, `INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,type,choice_config,is_published,is_visible)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8) RETURNING id,grading_rule_version`, course, b.Lesson, b.Title, b.Prompt, b.Max, b.Kind, config, b.Visible).Scan(&exercise, &version)
	}
	if err == nil && r.Method == "POST" {
		err = recordEvent(ctx, tx, u.ID, "exercise.create", course, "exercise", exercise)
	}
	courseRev, err := commitContent(ctx, tx, course, err)
	if err != nil {
		managementError(w, err)
		return
	}
	status := http.StatusCreated
	if editing {
		status = http.StatusOK
	}
	reply(w, status, map[string]any{"id": exercise, "revision": version, "course_revision": courseRev})
}

func choiceScore(config choiceConfig, selected []int, max int) (string, float64) {
	if slices.Equal(config.Correct, selected) {
		return "correct", float64(max)
	}
	if config.Partial {
		for _, key := range selected {
			if _, found := slices.BinarySearch(config.Correct, key); !found {
				return "incorrect", 0
			}
		}
		return "partial", float64(max) / 2
	}
	return "incorrect", 0
}

func (s *Server) answerChoice(w http.ResponseWriter, r *http.Request, u user, selected []int, revision int) {
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var kind, title, prompt string
	var course int64
	var max, version int
	var raw []byte
	// Writers lock the course before changing a question, lesson or roster.
	// Use the same order and read the current authorization after obtaining the lock.
	err = tx.QueryRowContext(ctx, `SELECT c.id FROM courses c JOIN exercises e ON e.course_id=c.id
 WHERE e.id=$1 AND e.type<>'programming' FOR SHARE OF c`, id(r)).Scan(&course)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 403, "请确认已选课、学习入口已开放且题目可见")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	var trial bool
	err = tx.QueryRowContext(ctx, `SELECT e.type,e.title,e.prompt_md,e.max_score,e.grading_rule_version,e.choice_config,
 ($3='admin' OR EXISTS (SELECT 1 FROM course_members WHERE course_id=c.id AND user_id=$2 AND role IN ('ta','teacher')))
 FROM course_exercises_v18 e JOIN courses c ON c.id=e.course_id
 LEFT JOIN course_members m ON m.course_id=c.id AND m.user_id=$2
 WHERE e.id=$1 AND e.type<>'programming' AND c.deleted_at IS NULL AND c.archived_at IS NULL
 AND ($3='admin' OR m.role IN ('teacher','ta') OR (m.role='student' AND c.learning_open AND e.effective_visible))`, id(r), u.ID, u.GlobalRole).Scan(&kind, &title, &prompt, &max, &version, &raw, &trial)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 403, "请确认已选课、学习入口已开放且题目可见")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	if revision != version {
		fail(w, 409, "题目已更新，请重新载入后作答")
		return
	}
	var config choiceConfig
	if err = json.Unmarshal(raw, &config); err != nil {
		managementError(w, err)
		return
	}
	if !validSelection(selected, len(config.Options)) || (kind == "single_choice" && len(selected) != 1) {
		fail(w, 400, "请选择有效选项")
		return
	}
	status, score := choiceScore(config, selected, max)
	result := map[string]any{"type": kind, "title": title, "prompt_md": prompt, "options": config.Options, "answer": selected, "revision": version, "max_score": max, "score": score, "status": status, "explanation_md": config.Explanation}
	snapshot, err := json.Marshal(result)
	if err != nil {
		managementError(w, err)
		return
	}
	var sid int64
	err = tx.QueryRowContext(ctx, "INSERT INTO exercise_submissions(course_id,exercise_id,user_id,choice_result,is_trial) VALUES($1,$2,$3,$4,$5) RETURNING id", course, id(r), u.ID, snapshot, trial).Scan(&sid)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	result["id"] = sid
	reply(w, 201, result)
}

const choiceSummary = `jsonb_build_object('status',s.choice_result->'status','score',s.choice_result->'score','max_score',s.choice_result->'max_score')`

func (s *Server) choiceHistory(w http.ResponseWriter, r *http.Request, u user) {
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			fail(w, 400, "无效的历史记录游标")
			return
		}
		before = n
	}
	s.queryJSON(w, r, `SELECT COALESCE((SELECT jsonb_agg(v.data ORDER BY v.id DESC) FROM (
 SELECT s.id, (CASE WHEN $4='admin' OR m.role IN ('teacher','ta') OR (c.learning_open AND e.effective_visible)
 THEN s.choice_result ELSE `+choiceSummary+` END)
 ||jsonb_build_object('id',s.id,'exercise_id',e.id,'created_at',s.created_at) AS data
 FROM exercise_submissions s WHERE s.exercise_id=e.id AND s.user_id=$2 AND s.choice_result IS NOT NULL
 AND ($3::bigint=0 OR s.id<$3) ORDER BY s.id DESC LIMIT 20) v),'[]')
 FROM course_exercises_v18 e JOIN courses c ON c.id=e.course_id
 LEFT JOIN course_members m ON m.course_id=e.course_id AND m.user_id=$2
 WHERE e.id=$1 AND e.type<>'programming' AND c.deleted_at IS NULL AND ($4='admin' OR m.role IS NOT NULL)`, id(r), u.ID, before, u.GlobalRole)
}
