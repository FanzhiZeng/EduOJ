package classroomapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// Membership assignment and account deactivation both affect the invariant
// that every active course has an active teacher. Serialize these rare writes.
const rosterLock = "SELECT pg_advisory_xact_lock(10837294)"

func (s *Server) users(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 160 {
		fail(w, 400, "查询过长")
		return
	}
	s.queryJSON(w, r, `SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY id),'[]') FROM (
      SELECT id,username,display_name,is_active,global_role FROM users
      WHERE $1='' OR strpos(lower(username),lower($1))>0 OR strpos(lower(email),lower($1))>0
      ORDER BY id LIMIT 100) v`, q)
}
func (s *Server) setUserActive(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	var b struct {
		Active *bool `json:"is_active"`
	}
	if !read(w, r, &b) {
		return
	}
	if b.Active == nil {
		fail(w, 400, "请选择账号状态")
		return
	}
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, rosterLock); err != nil {
		managementError(w, err)
		return
	}
	var role string
	var active bool
	err = tx.QueryRowContext(ctx, "SELECT global_role,is_active FROM users WHERE id=$1 FOR UPDATE", id(r)).Scan(&role, &active)
	if err != nil {
		managementError(w, err)
		return
	}
	if role == "admin" {
		fail(w, 403, "管理员账号受保护")
		return
	}
	if !*b.Active && active {
		var last bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM course_members m JOIN courses c ON c.id=m.course_id
          WHERE m.user_id=$1 AND m.role='teacher' AND c.status<>'archived' AND c.deleted_at IS NULL AND NOT EXISTS(
            SELECT 1 FROM course_members x JOIN users y ON y.id=x.user_id WHERE x.course_id=m.course_id AND x.role='teacher' AND x.user_id<>$1 AND y.is_active))`, id(r)).Scan(&last)
		if err != nil {
			managementError(w, err)
			return
		}
		if last {
			fail(w, 409, "请先为该教师的课程指派另一名教师")
			return
		}
	}
	if active != *b.Active {
		_, err = tx.ExecContext(ctx, "UPDATE users SET is_active=$2,password_version=password_version+1 WHERE id=$1", id(r), *b.Active)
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

func (s *Server) removeCourse(w http.ResponseWriter, r *http.Request, u user) {
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var course int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM courses WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id(r)).Scan(&course)
	if err != nil {
		managementError(w, err)
		return
	}
	err = tx.QueryRowContext(ctx, `UPDATE courses c SET deleted_at=now(),enrollment_mode='manual',status='archived',join_code=NULL WHERE c.id=$1
      AND ($3='admin' OR EXISTS(SELECT 1 FROM course_members m WHERE m.course_id=c.id AND m.user_id=$2 AND m.role='teacher')) RETURNING c.id`,
		course, u.ID, u.GlobalRole).Scan(&course)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 403, "需要课程教师权限")
		return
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
