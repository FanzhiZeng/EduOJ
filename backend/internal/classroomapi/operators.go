package classroomapi

import (
	"net/http"
)

// Membership assignment and account deactivation both affect the invariant
// that every active course has an active teacher. Serialize these rare writes.
const rosterLock = "SELECT pg_advisory_xact_lock(10837294)"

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
          WHERE m.user_id=$1 AND m.role='teacher' AND c.archived_at IS NULL AND c.status<>'archived' AND c.deleted_at IS NULL AND NOT EXISTS(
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
		if err == nil {
			action := "account.disable"
			if *b.Active {
				action = "account.enable"
			}
			err = recordEvent(ctx, tx, u.ID, action, 0, "user", id(r))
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
