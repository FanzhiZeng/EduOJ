package classroomapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

func auditCourse(ctx context.Context, tx *sql.Tx, actor, course int64, action string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json)
 SELECT $1,id,revision,$3,'course',id,jsonb_build_object('visibility',visibility,'enrollment_mode',enrollment_mode,
 'learning_open',learning_open,'archived',archived_at IS NOT NULL,'deleted',deleted_at IS NOT NULL)
 FROM courses WHERE id=$2`, actor, course, action)
	return err
}

func finishCourseChange(w http.ResponseWriter, r *http.Request, u user, tx *sql.Tx, action string, revision int64, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "课程已更新，请刷新后重试")
		return
	}
	if err == nil {
		err = auditCourse(r.Context(), tx, u.ID, id(r), action)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, map[string]int64{"revision": revision})
}

func validEnrollment(visibility, mode string) bool {
	return (visibility == "public" || visibility == "private") && (mode == "manual" || mode == "invite" || mode == "self" && visibility == "public")
}

func (s *Server) courseSettings(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Title, Description, Visibility string
		Cover                          *[]byte `json:"cover_jpeg"`
		Mode                           string  `json:"enrollment_mode"`
		Rotate                         bool    `json:"rotate_code"`
		Revision                       int64   `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if !validTitle(b.Title) || len(b.Description) > 8192 || strings.ContainsRune(b.Description, 0) || !validEnrollment(b.Visibility, b.Mode) || b.Rotate && b.Mode != "invite" || b.Revision < 1 {
		fail(w, 400, "请检查课程设置，私有课不能自助选课")
		return
	}
	ctx := r.Context()
	tx, err := staffTransaction(ctx, s.DB, u, id(r), true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var code string
	if b.Mode == "invite" {
		code, err = inviteCode()
		if err != nil {
			managementError(w, err)
			return
		}
	}
	var oldCover, newCover string
	// nil preserves the existing cover. Explicit empty bytes restore the default.
	if b.Cover != nil {
		err = tx.QueryRowContext(ctx, "SELECT coalesce(cover_key,'') FROM courses WHERE id=$1 AND revision=$2 FOR UPDATE", id(r), b.Revision).Scan(&oldCover)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "课程设置已变更，请刷新后核对")
			return
		}
		if err != nil {
			managementError(w, err)
			return
		}
		if len(*b.Cover) > 0 {
			img, e := cleanCover(*b.Cover)
			if e != nil {
				fail(w, 400, "封面格式或尺寸无效")
				return
			}
			newCover, err = s.storeCover(img)
			if err != nil {
				fail(w, 503, "封面保存失败，请稍后重试")
				return
			}
		}
	}
	var stored sql.NullString
	var next int64
	err = tx.QueryRowContext(ctx, `UPDATE courses SET title=$2,description=$3,visibility=$4,enrollment_mode=$5,
 cover_key=CASE WHEN $9 THEN NULLIF($10::text,'') ELSE cover_key END,
 join_code=CASE WHEN $5<>'invite' THEN NULL WHEN $6 OR join_code IS NULL THEN $7 ELSE join_code END,
 revision=revision+1 WHERE id=$1 AND revision=$8 RETURNING join_code,revision`, id(r), b.Title, b.Description, b.Visibility, b.Mode, b.Rotate, code, b.Revision, b.Cover != nil, newCover).Scan(&stored, &next)
	if errors.Is(err, sql.ErrNoRows) {
		s.discardCover(newCover)
		fail(w, 409, "课程设置已变更，请刷新后重试")
		return
	}
	if err == nil {
		err = auditCourse(ctx, tx, u.ID, id(r), "course.settings")
	}
	if err != nil {
		s.discardCover(newCover)
		managementError(w, err)
		return
	}
	// Don't remove either file if the commit acknowledgment was lost.
	if err = tx.Commit(); err != nil {
		managementError(w, err)
		return
	}
	if oldCover != "" {
		s.discardCover(oldCover)
	}
	reply(w, 200, map[string]any{"revision": next, "join_code": stored.String})
}

func (s *Server) learningAccess(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Open     *bool `json:"learning_open"`
		Revision int64 `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	ctx := r.Context()
	tx, err := staffTransaction(ctx, s.DB, u, id(r), false)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	if b.Open == nil || b.Revision < 1 {
		fail(w, 400, "缺少学习入口状态或课程版本")
		return
	}
	var next int64
	// Mirror the old course status during the transition, never change a child.
	err = tx.QueryRowContext(ctx, `UPDATE courses SET learning_open=$2,status=CASE WHEN $2 THEN 'published' ELSE 'draft' END,
 revision=revision+1 WHERE id=$1 AND revision=$3 RETURNING revision`, id(r), *b.Open, b.Revision).Scan(&next)
	finishCourseChange(w, r, u, tx, "course.learning_access", next, err)
}

func (s *Server) archive(w http.ResponseWriter, r *http.Request, u user) {
	s.changeArchive(w, r, u, false)
}
func (s *Server) restore(w http.ResponseWriter, r *http.Request, u user) {
	s.changeArchive(w, r, u, true)
}

func (s *Server) changeArchive(w http.ResponseWriter, r *http.Request, u user, restore bool) {
	var b struct {
		Revision int64 `json:"revision"`
	}
	if !read(w, r, &b) {
		return
	}
	ctx := r.Context()
	tx, err := courseStaffTransaction(ctx, s.DB, u, id(r), false, restore)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	if b.Revision < 1 {
		fail(w, 400, "缺少课程版本")
		return
	}
	var next int64
	action := "course.archive"
	if restore {
		action = "course.restore"
		var teacher bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM course_members m JOIN users a ON a.id=m.user_id
 WHERE m.course_id=$1 AND m.role='teacher' AND a.is_active)`, id(r)).Scan(&teacher)
		if err != nil {
			managementError(w, err)
			return
		}
		if !teacher {
			fail(w, 409, "请先恢复至少一名本课教师的账号")
			return
		}
		err = tx.QueryRowContext(ctx, `UPDATE courses SET archived_at=NULL,status=CASE WHEN learning_open THEN 'published' ELSE 'draft' END,
 enrollment_mode='manual',join_code=NULL,revision=revision+1 WHERE id=$1 AND revision=$2 AND archived_at IS NOT NULL RETURNING revision`, id(r), b.Revision).Scan(&next)
	} else {
		err = tx.QueryRowContext(ctx, `UPDATE courses SET status='archived',archived_at=now(),enrollment_mode='manual',join_code=NULL,
 revision=revision+1 WHERE id=$1 AND revision=$2 AND archived_at IS NULL RETURNING revision`, id(r), b.Revision).Scan(&next)
	}
	finishCourseChange(w, r, u, tx, action, next, err)
}

func (s *Server) removeCourse(w http.ResponseWriter, r *http.Request, u user) {
	ctx := r.Context()
	tx, err := courseStaffTransaction(ctx, s.DB, u, id(r), false, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var next int64
	err = tx.QueryRowContext(ctx, `UPDATE courses SET deleted_at=now(),enrollment_mode='manual',status='archived',
 join_code=NULL,revision=revision+1 WHERE id=$1 RETURNING revision`, id(r)).Scan(&next)
	finishCourseChange(w, r, u, tx, "course.delete", next, err)
}
