package classroomapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"eduoj.local/backend/internal/teaching"
	"github.com/jackc/pgx/v5/pgconn"
)

func validTitle(v string) bool {
	return strings.TrimSpace(v) != "" && !strings.ContainsRune(v, 0) && utf8.RuneCountInString(v) <= 160
}

func staffTransaction(ctx context.Context, db *sql.DB, actor user, course int64, allowTA bool) (*sql.Tx, error) {
	return courseStaffTransaction(ctx, db, actor, course, allowTA, false)
}

func courseStaffTransaction(ctx context.Context, db *sql.DB, actor user, course int64, allowTA, includeArchived bool) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, rosterLock); err != nil {
		tx.Rollback()
		return nil, err
	}
	// Lock before reading membership. After waiting for a simultaneous membership
	// change, the following SELECT observes the newly committed role.
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM courses WHERE id=$1 AND deleted_at IS NULL AND ($2 OR (archived_at IS NULL AND status<>'archived')) FOR UPDATE", course, includeArchived).Scan(&id)
	if err == nil {
		var allowed bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE u.id=$1 AND u.is_active AND
          (u.global_role='admin' OR EXISTS(SELECT 1 FROM course_members m WHERE m.course_id=$2 AND m.user_id=u.id
            AND (m.role='teacher' OR ($3 AND m.role='ta')))))`, actor.ID, course, allowTA).Scan(&allowed)
		if err == nil && !allowed {
			err = teaching.ErrForbidden
		}
	}
	if err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			err = teaching.ErrForbidden
		}
		return nil, err
	}
	return tx, nil
}
func managementError(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, teaching.ErrForbidden):
		fail(w, 403, "该课程不允许当前操作")
	case errors.Is(err, sql.ErrNoRows):
		fail(w, 404, "课程成员或资源不存在")
	case errors.As(err, &pg) && pg.Code == "23505":
		fail(w, 409, "标识已被使用")
	default:
		fail(w, 503, "操作暂不可用")
	}
}

var slugRE = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,62}$")

func inviteCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	for i, v := range b {
		b[i] = alphabet[int(v)%len(alphabet)]
	}
	return string(b[:]), nil
}
func (s *Server) createCourse(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	var b struct {
		Title, Slug, Teacher, Visibility, Description string
		Mode                                          string `json:"enrollment_mode"`
	}
	if !read(w, r, &b) {
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if b.Visibility == "" {
		b.Visibility = "private"
	}
	if b.Mode == "" {
		b.Mode = "manual"
	}
	if !validTitle(b.Title) || !slugRE.MatchString(b.Slug) || !validEnrollment(b.Visibility, b.Mode) || len(b.Description) > 8192 || strings.ContainsRune(b.Description, 0) {
		fail(w, 400, "请核对课程名称、标识和可见性")
		return
	}
	var code any
	if b.Mode == "invite" {
		v, err := inviteCode()
		if err != nil {
			managementError(w, err)
			return
		}
		code = v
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
	var teacher, course int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE (username=$1 OR email=$1) AND is_active", strings.ToLower(strings.TrimSpace(b.Teacher))).Scan(&teacher)
	if err == nil {
		err = tx.QueryRowContext(ctx, `INSERT INTO courses(slug,title,description,visibility,join_code,created_by,enrollment_mode)
      VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, b.Slug, b.Title, b.Description, b.Visibility, code, u.ID, b.Mode).Scan(&course)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO course_members VALUES ($1,$2,'teacher')", course, teacher)
	}
	if err == nil {
		err = auditCourse(ctx, tx, u.ID, course, "course.create")
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 201, map[string]any{"id": course, "join_code": code, "revision": 1, "visibility": b.Visibility, "learning_open": false, "enrollment_mode": b.Mode})
}
func (s *Server) members(w http.ResponseWriter, r *http.Request, u user) {
	tx, err := courseStaffTransaction(r.Context(), s.DB, u, id(r), true, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	type member struct {
		ID          int64  `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
	}
	rows, err := tx.QueryContext(r.Context(), `SELECT u.id,u.username,u.display_name,m.role FROM course_members m JOIN users u ON u.id=m.user_id
       WHERE m.course_id=$1 ORDER BY u.username`, id(r))
	if err != nil {
		managementError(w, err)
		return
	}
	defer rows.Close()
	data := []member{}
	for rows.Next() {
		var m member
		if err = rows.Scan(&m.ID, &m.Username, &m.DisplayName, &m.Role); err != nil {
			managementError(w, err)
			return
		}
		data = append(data, m)
	}
	if err = rows.Err(); err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, data)
}
func (s *Server) memberChange(w http.ResponseWriter, r *http.Request, u user) {
	course, ctx := id(r), r.Context()
	var b struct{ Login, Role string }
	add := r.Method == http.MethodPost
	remove := r.Method == "DELETE"
	if add {
		var student struct{ Login string }
		if !read(w, r, &student) {
			return
		}
		b.Login = student.Login
		b.Role = "student"
	} else if !remove {
		if !read(w, r, &b) {
			return
		}
		if b.Role != "student" && b.Role != "ta" && b.Role != "teacher" {
			fail(w, 400, "课程角色无效")
			return
		}
	}
	tx, err := staffTransaction(ctx, s.DB, u, course, add)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var target int64
	var targetAdmin bool
	if remove {
		target, err = strconv.ParseInt(r.PathValue("member"), 10, 64)
		if err != nil {
			fail(w, 400, "成员标识无效")
			return
		}
	} else {
		err = tx.QueryRowContext(ctx, "SELECT id,global_role='admin' FROM users WHERE (username=$1 OR email=$1) AND is_active", strings.ToLower(strings.TrimSpace(b.Login))).Scan(&target, &targetAdmin)
		if err != nil {
			managementError(w, err)
			return
		}
	}
	var old string
	err = tx.QueryRowContext(ctx, "SELECT role FROM course_members WHERE course_id=$1 AND user_id=$2", course, target).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		managementError(w, err)
		return
	}
	if add && old != "" {
		reply(w, 200, map[string]bool{"added": false})
		return
	}
	if !remove && old == b.Role {
		reply(w, 200, nil)
		return
	}
	if b.Role == "student" && targetAdmin {
		fail(w, 403, "平台管理员无需添加为学生")
		return
	}
	if b.Role != "teacher" {
		var last bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM course_members WHERE course_id=$1 AND user_id=$2 AND role='teacher')
         AND NOT EXISTS(SELECT 1 FROM course_members m JOIN users u ON u.id=m.user_id WHERE course_id=$1 AND user_id<>$2 AND role='teacher' AND u.is_active)`, course, target).Scan(&last)
		if err != nil {
			managementError(w, err)
			return
		}
		if last {
			fail(w, 409, "课程至少需要保留一名教师")
			return
		}
	}

	if remove {
		err = tx.QueryRowContext(ctx, "DELETE FROM course_members WHERE course_id=$1 AND user_id=$2 RETURNING user_id", course, target).Scan(&target)
	} else if add {
		_, err = tx.ExecContext(ctx, "INSERT INTO course_members(course_id,user_id,role) VALUES($1,$2,'student') ON CONFLICT DO NOTHING", course, target)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO course_members(course_id,user_id,role) VALUES ($1,$2,$3)
           ON CONFLICT(course_id,user_id) DO UPDATE SET role=excluded.role`, course, target, b.Role)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json)
  SELECT $1,id,revision,'member.change','user',$3,jsonb_build_object('before',$4::text,'after',$5::text)
  FROM courses WHERE id=$2`, u.ID, course, target, old, b.Role)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		managementError(w, err)
		return
	}
	if add {
		reply(w, 201, map[string]bool{"added": true})
		return
	}
	reply(w, 200, nil)
}
func (s *Server) joinByCode(w http.ResponseWriter, r *http.Request, u user) {
	var b struct{ Code string }
	if !read(w, r, &b) {
		return
	}
	if !s.allow(w, r, "invite:"+strconv.FormatInt(u.ID, 10), time.Minute, 15) {
		return
	}

	course, err := teaching.JoinByCode(r.Context(), s.DB, u.ID, strings.ToUpper(strings.TrimSpace(b.Code)))
	if errors.Is(err, teaching.ErrForbidden) {
		fail(w, 403, "邀请码无效")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, map[string]int64{"id": course})
}

func (s *Server) chapter(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Title          string
		Order          int   `json:"sort_order"`
		Visible        bool  `json:"is_visible"`
		Preview        bool  `json:"is_free_preview"`
		CourseRevision int64 `json:"course_revision"`
	}
	if !read(w, r, &b) {
		return
	}
	if !validTitle(b.Title) {
		fail(w, 400, "请填写章节名称")
		return
	}
	course, ctx := id(r), r.Context()
	tx, err := staffTransaction(ctx, s.DB, u, course, true)
	if err != nil {
		managementError(w, err)
		return
	}
	defer tx.Rollback()
	var key int64
	if r.Method == "POST" {
		err = tx.QueryRowContext(ctx, "INSERT INTO chapters(course_id,title,sort_order,is_visible,is_free_preview) VALUES ($1,$2,$3,$4,$5) RETURNING id", course, strings.TrimSpace(b.Title), b.Order, b.Visible, b.Preview).Scan(&key)
		if err == nil {
			err = recordEvent(ctx, tx, u.ID, "chapter.create", course, "chapter", key)
		}
	} else {
		key, err = strconv.ParseInt(r.PathValue("chapter"), 10, 64)
		if err != nil {
			fail(w, 400, "章节标识无效")
			return
		}
		var owned bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM chapters WHERE id=$1 AND course_id=$2)", key, course).Scan(&owned); err != nil {
			managementError(w, err)
			return
		}
		if !owned {
			fail(w, 404, "章节不存在")
			return
		}
		change, ok := beginChange(w, r, tx, course, b.CourseRevision, "chapter", key)
		if !ok {
			return
		}
		err = tx.QueryRowContext(ctx, "UPDATE chapters SET title=$3,sort_order=$4,is_visible=$5,is_free_preview=$6 WHERE id=$2 AND course_id=$1 RETURNING id", course, key, strings.TrimSpace(b.Title), b.Order, b.Visible, b.Preview).Scan(&key)
		if err == nil {
			err = change.record(ctx, tx, u.ID)
		}
	}
	courseRev, err := commitContent(ctx, tx, course, err)
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 200, map[string]int64{"id": key, "course_revision": courseRev})
}
