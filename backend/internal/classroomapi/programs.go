package classroomapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type problemSample struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

type problemDraft struct {
	Checker         *string           `json:"checker_code"`
	Revision        int64             `json:"revision"`
	TemplateVersion int               `json:"template_version"`
	Title           string            `json:"title"`
	Prompt          string            `json:"prompt_md"`
	Max             int               `json:"max_score"`
	Time            int               `json:"time_limit_ms"`
	Memory          int               `json:"memory_limit_mb"`
	Samples         []problemSample   `json:"samples"`
	Languages       []string          `json:"languages"`
	Codes           map[string]string `json:"starter_codes"`
}

// Only the owner can change a source. Course bindings pin immutable versions.
func (s *Server) saveProblem(w http.ResponseWriter, r *http.Request, u user) {
	var b problemDraft
	if !read(w, r, &b) {
		return
	}
	if b.Checker != nil && (len(*b.Checker) > 65536 || strings.ContainsRune(*b.Checker, 0) || strings.TrimSpace(*b.Checker) == "") {
		fail(w, 400, "Checker 不能为空或超过 64 KiB")
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if !validTitle(b.Title) || strings.TrimSpace(b.Prompt) == "" || !validChoiceText(b.Prompt, 32000) {
		fail(w, 400, "请检查标题和题面（最多 32000 字）")
		return
	}
	if b.Max < 1 || b.Max > 100000 || b.Time < 100 || b.Time > 5000 || b.Memory < 32 || b.Memory > 512 {
		fail(w, 400, "满分 1–100000，时间 100–5000 ms，内存 32–512 MiB")
		return
	}
	if len(b.Samples) > 20 {
		fail(w, 400, "最多 20 组题面样例")
		return
	}
	if b.Samples == nil {
		b.Samples = []problemSample{}
	}
	for _, sample := range b.Samples {
		if !validChoiceText(sample.Input, 4000) || !validChoiceText(sample.Output, 4000) || (sample.Input == "" && sample.Output == "") {
			fail(w, 400, "请检查样例，每个输入或输出最多 4000 字，不能同时为空")
			return
		}
	}
	if !validateTemplates(w, b.Languages, b.Codes) {
		return
	}
	if b.Codes == nil {
		b.Codes = map[string]string{}
	}
	ctx := r.Context()
	if r.Method == "PUT" && id(r) <= 0 {
		fail(w, 400, "无效题号")
		return
	}
	tx, err := bankTx(ctx, s.DB, u, id(r))
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	samples, _ := json.Marshal(b.Samples)
	var key, revision int64
	var version, cases int
	action, status := "exercise.create", 201
	if r.Method == "POST" {
		if b.Revision != 0 || b.TemplateVersion != 0 {
			fail(w, 400, "新题请勿指定旧版本")
			return
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO exercises(bank_owner_id,title,prompt_md,max_score,type)
 VALUES($1,$2,$3,$4,'programming') RETURNING id,grading_rule_version`, u.ID, b.Title, b.Prompt, b.Max).Scan(&key, &revision)
		if err == nil {
			err = tx.QueryRowContext(ctx, `INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb,samples_json,allowed_languages)
    VALUES($1,$2,$3,$4,$5) RETURNING template_version,testcase_version`, key, b.Time, b.Memory, samples, b.Languages).Scan(&version, &cases)
		}
	} else {
		action, status = "exercise.edit", 200
		key = id(r)
		if b.TemplateVersion < 1 || b.Revision < 1 {
			fail(w, 400, "请指定题目版本")
			return
		}
		err = tx.QueryRowContext(ctx, `UPDATE exercises SET title=$1,prompt_md=$2,max_score=$3,grading_rule_version=grading_rule_version+1,
  bank_revision=bank_revision+1,bank_updated_at=now() WHERE id=$4 AND bank_owner_id=$5 AND type='programming' AND grading_rule_version=$6
  RETURNING grading_rule_version`, b.Title, b.Prompt, b.Max, key, u.ID, b.Revision).Scan(&revision)
		if err == nil {
			codes, _ := json.Marshal(b.Codes)
			err = tx.QueryRowContext(ctx, `UPDATE oj_problems p SET time_limit_ms=$1,memory_limit_mb=$2,samples_json=$3,allowed_languages=$4,
    template_version=template_version+CASE WHEN allowed_languages<>$4 OR EXISTS(
    SELECT 1 FROM jsonb_each_text($7::jsonb) v LEFT JOIN oj_problem_templates t ON t.exercise_id=p.exercise_id AND t.language=v.key
    WHERE t.starter_code IS DISTINCT FROM v.value) THEN 1 ELSE 0 END
    WHERE exercise_id=$5 AND template_version=$6 RETURNING template_version,testcase_version`,
				b.Time, b.Memory, samples, b.Languages, key, b.TemplateVersion, codes).Scan(&version, &cases)
		}
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "题目、分值或模板已变更，请刷新后重新编辑")
			return
		}
	}
	if err == nil {
		err = pinChecker(ctx, tx, u.ID, key, b.Checker)
		if errors.Is(err, errUncompiled) {
			fail(w, 409, err.Error())
			return
		}
	}
	if err == nil {
		err = writeTemplates(ctx, tx, key, b.Codes)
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
	reply(w, status, map[string]any{"id": key, "revision": revision, "template_version": version, "testcase_version": cases})
}
