package classroomapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
)

// Call only after staffTransaction locks the course. Snapshot only the affected
// subtree. Each key is an exercise ID, including any which move between parents.
func contentSnapshot(ctx context.Context, tx *sql.Tx, course int64, kind string, key int64) ([]byte, error) {
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(jsonb_object_agg(id,jsonb_build_object(
 'visible',effective_visible,'purpose',purpose,'counted',effective_visible AND purpose='graded',
 'max_score',max_score)),'{}') FROM exercise_access_v14
 WHERE course_id=$1 AND (CASE $2::text WHEN 'chapter' THEN chapter_id WHEN 'lesson' THEN lesson_id ELSE id END)=$3`,
		course, kind, key).Scan(&data)
	return data, err
}

// Read under the same course lock even for edits that leave the revision unchanged.
func commitContent(ctx context.Context, tx *sql.Tx, course int64, err error) (int64, error) {
	var revision int64
	if err == nil {
		err = tx.QueryRowContext(ctx, "SELECT revision FROM courses WHERE id=$1", course).Scan(&revision)
	}
	if err == nil {
		err = tx.Commit()
	}
	return revision, err
}

type contentChange struct {
	course, key int64
	kind        string
	before      []byte
}

func beginChange(w http.ResponseWriter, r *http.Request, tx *sql.Tx, course, revision int64, kind string, key int64) (*contentChange, bool) {
	var ok bool
	if err := tx.QueryRowContext(r.Context(), "SELECT revision=$2 FROM courses WHERE id=$1", course, revision).Scan(&ok); err != nil {
		managementError(w, err)
		return nil, false
	}
	if !ok {
		fail(w, 409, "课程内容已变更，请刷新后重试")
		return nil, false
	}
	data, err := contentSnapshot(r.Context(), tx, course, kind, key)
	if err != nil {
		managementError(w, err)
		return nil, false
	}
	return &contentChange{course, key, kind, data}, true
}

func (change *contentChange) record(ctx context.Context, tx *sql.Tx, actor int64) error {
	if change == nil {
		return nil
	}
	after, err := contentSnapshot(ctx, tx, change.course, change.kind, change.key)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH bumped AS (
 UPDATE courses SET revision=revision+1 WHERE id=$1 RETURNING id,revision)
 INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json)
 SELECT $2,id,revision,'content.visibility',$3,$4,
 jsonb_build_object('before',$5::jsonb,'after',$6::jsonb) FROM bumped`, change.course, actor, change.kind, change.key, json.RawMessage(change.before), json.RawMessage(after))
	return err
}

func (s *Server) exerciseVisibility(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Visible        *bool `json:"is_visible"`
		CourseRevision int64 `json:"course_revision"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Visible == nil || b.CourseRevision < 1 {
		fail(w, 400, "请指定可见性和课程版本")
		return
	}
	ctx := r.Context()
	var course int64
	if err := s.DB.QueryRowContext(ctx, "SELECT course_id FROM exercises WHERE id=$1 AND course_id IS NOT NULL", id(r)).Scan(&course); err != nil {
		managementError(w, err)
		return
	}
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	change, ok := beginChange(w, r, tx, course, b.CourseRevision, "exercise", id(r))
	if !ok {
		return
	}
	if *b.Visible {
		var unready bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM oj_problems p WHERE p.exercise_id=$1
    AND NOT EXISTS(SELECT 1 FROM oj_testcases t WHERE t.exercise_id=p.exercise_id AND t.testcase_version=p.testcase_version))`, id(r)).Scan(&unready)
		if err != nil {
			managementError(w, err)
			return
		}
		if unready {
			fail(w, 409, "请先保存测试数据，再显示编程题")
			return
		}
	}
	var version int64
	err = tx.QueryRowContext(ctx, `UPDATE exercises SET is_visible=$2,is_published=$2,grading_rule_version=grading_rule_version+1
 WHERE id=$1 AND course_id=$3 RETURNING grading_rule_version`, id(r), *b.Visible, course).Scan(&version)
	if err == nil {
		err = change.record(ctx, tx, u.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, map[string]int64{"revision": version, "course_revision": b.CourseRevision + 1})
}

func checkLessonChange(w http.ResponseWriter, r *http.Request, tx *sql.Tx, course, key, rev int64, chapter, asset *int64, visible, material, preview bool) (*contentChange, bool) {
	var changed bool
	err := tx.QueryRowContext(r.Context(), `SELECT chapter_id IS DISTINCT FROM $3 OR primary_asset_id IS DISTINCT FROM $4
 OR is_visible<>$5 OR asset_visible<>$6 OR is_free_preview<>$7 FROM lessons WHERE course_id=$1 AND id=$2`,
		course, key, chapter, asset, visible, material, preview).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "找不到本课课时")
		return nil, false
	}
	if err != nil {
		managementError(w, err)
		return nil, false
	}
	if !changed {
		return nil, true
	}
	return beginChange(w, r, tx, course, rev, "lesson", key)
}
