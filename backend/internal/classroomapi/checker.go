package classroomapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"eduoj.local/backend/internal/checker"
	"eduoj.local/backend/internal/teaching"
)

func (s *Server) checkerDefault(w http.ResponseWriter, r *http.Request, u user) {
	reply(w, 200, map[string]any{"code": checker.Default, "templates": checker.Templates()})
}
func (s *Server) compileChecker(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Code string `json:"code"`
	}
	if !read(w, r, &b) {
		return
	}
	if !teaching.ValidSource(b.Code) || strings.TrimSpace(b.Code) == "" {
		fail(w, 400, "请输入有效的 Checker 源码，最多 64 KiB")
		return
	}
	if !s.allow(w, r, "checker:"+strconv.FormatInt(u.ID, 10), time.Minute, 6) {
		return
	}
	var build int64
	err := s.DB.QueryRowContext(r.Context(), `INSERT INTO checker_builds(owner_id,digest,code) VALUES($1,$2,$3)
 ON CONFLICT(owner_id) DO UPDATE SET id=DEFAULT,code=excluded.code,digest=excluded.digest,status='Pending',
 created_at=now(),message='',lease_until=NULL,attempt=0
 WHERE checker_builds.status NOT IN ('Pending','Compiling') OR (checker_builds.created_at<=now()-interval '90 seconds'
 AND (checker_builds.status='Pending' OR checker_builds.lease_until<=now()))
 RETURNING id`, u.ID, checker.Digest(b.Code), b.Code).Scan(&build)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "已有 Checker 正在编译，请稍后再试")
		return
	}
	if err != nil {
		managementError(w, err)
		return
	}
	reply(w, 202, map[string]int64{"id": build})
}
func (s *Server) checkerResult(w http.ResponseWriter, r *http.Request, u user) {
	s.queryJSON(w, r, `SELECT CASE
 WHEN status IN ('Pending','Compiling') AND created_at<=now()-interval '90 seconds'
      AND (status='Pending' OR lease_until<=now())
 THEN jsonb_build_object('status','SE','message','编译服务未及时响应，请重新编译。')
 ELSE jsonb_build_object('status',status,'message',message,
 'delayed',status='Pending' AND created_at<=now()-interval '15 seconds') END
 FROM checker_builds WHERE id=$1 AND owner_id=$2`, id(r), u.ID)
}

var errUncompiled = errors.New("请先编译当前 Checker，再保存题目")

// An omitted field from an older client must never reset a custom checker.
func pinChecker(ctx context.Context, tx *sql.Tx, owner, key int64, requested *string) error {
	var previous sql.NullInt64
	var oldCode string
	if err := tx.QueryRowContext(ctx, `SELECT p.checker_id,coalesce(s.code,'') FROM oj_problems p
 LEFT JOIN checker_sources s ON s.id=p.checker_id WHERE p.exercise_id=$1`, key).Scan(&previous, &oldCode); err != nil {
		return err
	}
	if requested == nil && previous.Valid {
		return nil
	}
	code := checker.Default
	if requested != nil {
		code = *requested
	}
	if previous.Valid && oldCode == code {
		return nil
	}
	digest := checker.Digest(code)
	if code != checker.Default {
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM checker_builds
   WHERE owner_id=$1 AND digest=$2 AND status='OK')`, owner, digest).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errUncompiled
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO checker_sources(digest,code) VALUES($1,$2) ON CONFLICT(digest) DO NOTHING", digest, code); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE oj_problems SET checker_id=(SELECT id FROM checker_sources WHERE digest=$1) WHERE exercise_id=$2", digest, key)
	return err
}
