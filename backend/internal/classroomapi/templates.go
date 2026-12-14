package classroomapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

func supportedLanguage(lang string) bool { return lang == "c" || lang == "cpp" || lang == "python3" }

func (s *Server) saveTemplates(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Version   int               `json:"template_version"`
		Languages []string          `json:"languages"`
		Codes     map[string]string `json:"starter_codes"`
	}
	if !read(w, r, &b) {
		return
	}
	if !validateTemplates(w, b.Languages, b.Codes) {
		return
	}
	var course int64
	ctx := r.Context()
	err := s.DB.QueryRowContext(ctx, "SELECT course_id FROM exercises WHERE id=$1 AND type='programming' AND bank_version_id IS NULL AND course_id IS NOT NULL", id(r)).Scan(&course)
	if err != nil {
		managementError(w, err)
		return
	}
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var next int
	err = tx.QueryRowContext(ctx, "UPDATE oj_problems SET allowed_languages=$2,template_version=template_version+1 WHERE exercise_id=$1 AND template_version=$3 RETURNING template_version", id(r), b.Languages, b.Version).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "模板已更新，请刷新后编辑")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	if err = writeTemplates(ctx, tx, id(r), b.Codes); err != nil {
		managementError(w, err)
		return
	}
	if err = recordEvent(ctx, tx, u.ID, "exercise.templates", course, "exercise", id(r)); err != nil {
		managementError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, map[string]int{"template_version": next})
}

func validateTemplates(w http.ResponseWriter, languages []string, codes map[string]string) bool {
	seen := map[string]bool{}
	for _, lang := range languages {
		if !supportedLanguage(lang) || seen[lang] {
			fail(w, 400, "语言选项无效或重复")
			return false
		}
		seen[lang] = true
	}
	if len(seen) == 0 {
		fail(w, 400, "请至少启用一种语言")
		return false
	}
	for lang, src := range codes {
		if !supportedLanguage(lang) || len(src) > 65536 || strings.ContainsRune(src, 0) {
			fail(w, 400, "无效的模板或模板超过 64 KiB")
			return false
		}
	}
	return true
}

func writeTemplates(ctx context.Context, tx *sql.Tx, exercise int64, codes map[string]string) error {
	for lang, src := range codes {
		_, err := tx.ExecContext(ctx, `INSERT INTO oj_problem_templates(exercise_id,language,starter_code) VALUES($1,$2,$3)
 ON CONFLICT(exercise_id,language) DO UPDATE SET starter_code=EXCLUDED.starter_code`, exercise, lang, src)
		if err != nil {
			return err
		}
	}
	return nil
}
