package classroomapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"eduoj.local/backend/internal/accounts"
)

func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	var b struct {
		Current string `json:"current_password"`
		Version int64  `json:"password_version"`
	}
	if !read(w, r, &b) {
		return
	}
	if len(b.Current) == 0 || len(b.Current) > 72 || b.Version <= 0 || id(r) <= 0 {
		fail(w, 400, "请验证管理员密码并刷新账号列表")
		return
	}
	if id(r) == u.ID {
		fail(w, 409, "管理员请在个人中心修改自己的密码")
		return
	}
	if !s.allow(w, r, "change-password:"+strconv.FormatInt(u.ID, 10), time.Minute, 5) {
		return
	}
	password, err := accounts.ResetUser(r.Context(), s.DB, u.ID, u.Version, id(r), b.Version, b.Current)
	switch {
	case errors.Is(err, accounts.ErrOperator):
		fail(w, 403, "请核对管理员密码或重新登录")
	case errors.Is(err, accounts.ErrTarget):
		fail(w, 409, "账号不可重置或状态已变更，请刷新用户列表")
	case err != nil:
		fail(w, 503, "重置结果未确认，请刷新用户列表后核对")
	default:
		reply(w, 200, map[string]string{"temporary_password": password})
	}
}
