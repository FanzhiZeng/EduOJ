package classroomapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"eduoj.local/backend/internal/accounts"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

const cookieName = "__Host-eduoj_refresh"
const sessionTTL = 7 * 24 * time.Hour
const issuer = "eduoj"

var usernameRE = regexp.MustCompile("^[a-z0-9_][a-z0-9_-]{2,31}$")

// Valid cost-12 verifier used to keep the unknown-user path comparable.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("unusable-login-verifier"), 12)

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "register:"+clientIP(r), time.Minute, 6) {
		return
	}
	var b struct {
		Username, Email, Password string
		DisplayName               string `json:"display_name"`
	}
	if !read(w, r, &b) {
		return
	}
	b.Username = strings.ToLower(strings.TrimSpace(b.Username))
	b.Email = strings.ToLower(strings.TrimSpace(b.Email))
	b.DisplayName = strings.TrimSpace(b.DisplayName)
	if b.Username == accounts.AdminName || b.Email == accounts.AdminEmail {
		fail(w, 409, "账号或邮箱已被使用")
		return
	}
	addr, err := mail.ParseAddress(b.Email)
	if err != nil || addr.Address != b.Email || len(b.Email) > 254 || !usernameRE.MatchString(b.Username) ||
		len(b.Password) < 8 || len(b.Password) > 72 || utf8.RuneCountInString(b.DisplayName) > 80 {
		fail(w, 400, "请输入有效邮箱、3–32 位用户名及 8–72 字节密码")
		return
	}
	if b.DisplayName == "" {
		b.DisplayName = b.Username
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(b.Password), 12)
	if err != nil {
		fail(w, 400, "密码无效")
		return
	}
	var u user
	err = s.DB.QueryRowContext(r.Context(), `WITH registered AS (INSERT INTO users(username,email,password_hash,display_name)
      VALUES ($1,$2,$3,$4) RETURNING id,username,display_name,global_role),
 logged AS (INSERT INTO platform_events(actor_id,action,target_type,target_id)
    SELECT id,'auth.register','user',id FROM registered)
 SELECT * FROM registered`, b.Username, b.Email, string(hash), b.DisplayName).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.GlobalRole)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		fail(w, 409, "账号或邮箱已被使用")
		return
	}
	if err != nil {
		fail(w, 503, "注册暂不可用")
		return
	}
	reply(w, 201, u)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "login:"+clientIP(r), time.Minute, 12) {
		return
	}
	var b struct{ Login, Password string }
	if !read(w, r, &b) {
		return
	}
	var id, version int64
	var hash string
	var active bool
	err := s.DB.QueryRowContext(r.Context(), `SELECT u.id,u.password_hash,u.is_active,u.password_version FROM users u
 LEFT JOIN account_password_resets p ON p.user_id=u.id AND p.ended_at IS NULL
 WHERE (u.username=$1 OR u.email=$1) AND (p.id IS NULL OR p.expires_at>now())`,
		strings.ToLower(strings.TrimSpace(b.Login))).Scan(&id, &hash, &active, &version)
	if errors.Is(err, sql.ErrNoRows) {
		hash = string(dummyHash)
	} else if err != nil {
		fail(w, 503, "登录暂不可用")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(b.Password)) != nil || !active {
		// Never retain a submitted login string or claim the target was the actor.
		if recordEvent(r.Context(), s.DB, 0, "auth.rejected", 0, "user", id) != nil {
			log.Print("audit unavailable for rejected login")
		}
		fail(w, 401, "账号或密码错误")
		return
	}
	token, err := randomKey()
	if err != nil {
		fail(w, 503, "会话暂不可用")
		return
	}
	sid := sessionID(token)
	sessionValue := strconv.FormatInt(id, 10)
	if version != 1 {
		sessionValue += ":" + strconv.FormatInt(version, 10)
	}
	if err = s.Cache.Set(r.Context(), "eduoj:session:"+sid, sessionValue, sessionTTL).Err(); err != nil {
		fail(w, 503, "会话暂不可用")
		return
	}
	if recordEvent(r.Context(), s.DB, id, "auth.login", 0, "user", id) != nil {
		_ = s.Cache.Del(r.Context(), "eduoj:session:"+sid).Err()
		fail(w, 503, "登录暂不可用")
		return
	}
	http.SetCookie(w, sessionCookie(token, int(sessionTTL.Seconds())))
	s.access(w, id, sid)
}
func sessionID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
func sessionCookie(token string, age int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: age}
}
func (s *Server) access(w http.ResponseWriter, id int64, sid string) {
	now := time.Now()
	claims := jwt.RegisteredClaims{Issuer: issuer, Subject: strconv.FormatInt(id, 10), ID: sid, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Minute))}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.SigningKey)
	if err != nil {
		fail(w, 503, "会话暂不可用")
		return
	}
	reply(w, 200, map[string]any{"access_token": token, "expires_in": 1800})
}
func (s *Server) session(ctx context.Context, sid string) (user, error) {
	var u user
	value, err := s.Cache.Get(ctx, "eduoj:session:"+sid).Result()
	if err != nil {
		return u, err
	}
	uid, version, found := strings.Cut(value, ":")
	if !found {
		version = "1"
	} // Existing M2a sessions predate the password-version column.
	userID, parseErr := strconv.ParseInt(uid, 10, 64)
	v, versionErr := strconv.ParseInt(version, 10, 64)
	if parseErr != nil || versionErr != nil {
		return u, redis.Nil
	}
	err = s.DB.QueryRowContext(ctx, `SELECT u.id,u.username,u.display_name,u.global_role,u.password_version,p.id IS NOT NULL FROM users u
 LEFT JOIN account_password_resets p ON p.user_id=u.id AND p.ended_at IS NULL
 WHERE u.id=$1 AND u.password_version=$2 AND u.is_active AND (p.id IS NULL OR p.expires_at>now())`, userID, v).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.GlobalRole, &u.Version, &u.MustChange)
	return u, err
}
func sessionError(w http.ResponseWriter, err error) {
	if errors.Is(err, redis.Nil) || errors.Is(err, sql.ErrNoRows) {
		fail(w, 401, "请重新登录")
		return
	}
	fail(w, 503, "会话暂不可用")
}
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(cookie.Value) != 64 {
		fail(w, 401, "请重新登录")
		return
	}
	sid := sessionID(cookie.Value)
	u, err := s.session(r.Context(), sid)
	if err != nil {
		sessionError(w, err)
		return
	}
	s.access(w, u.ID, sid)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		sid := sessionID(c.Value)
		account, lookup := s.session(r.Context(), sid)
		removed, err := s.Cache.Del(r.Context(), "eduoj:session:"+sid).Result()
		if err != nil {
			fail(w, 503, "注销暂不可用")
			return
		}
		// Never keep a session active because logging is unavailable.
		if removed > 0 && (lookup != nil || recordEvent(r.Context(), s.DB, account.ID, "auth.logout", 0, "user", account.ID) != nil) {
			log.Print("no attributable logout audit for removed session")
		}
	}
	http.SetCookie(w, sessionCookie("", -1))
	reply(w, 200, nil)
}
func (s *Server) optionalUser(next userHandler) http.HandlerFunc {
	authenticated := s.withUser(next)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			next(w, r, user{GlobalRole: "guest"})
			return
		}
		authenticated(w, r)
	}
}

func (s *Server) withUser(next userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(token) > 4096 {
			fail(w, 401, "请登录")
			return
		}
		c := new(jwt.RegisteredClaims)
		_, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return s.SigningKey, nil },
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired())
		if err != nil || len(c.ID) != 64 {
			fail(w, 401, "登录已过期")
			return
		}
		u, err := s.session(r.Context(), c.ID)
		if err != nil {
			sessionError(w, err)
			return
		}
		if c.Subject != strconv.FormatInt(u.ID, 10) {
			fail(w, 401, "会话无效")
			return
		}
		if u.MustChange && r.Pattern != "GET /api/v1/me" && r.Pattern != "POST /api/v1/me/password" {
			fail(w, 403, "请先将临时密码改为个人密码")
			return
		}
		if r.URL.Path == "/api/v1/submissions/stream" {
			ctx, cancel := context.WithDeadline(r.Context(), c.ExpiresAt.Time)
			defer cancel()
			r = r.WithContext(context.WithValue(ctx, sessionKey{}, c.ID))
		}
		next(w, r, u)
	}
}

func (s *Server) changeAdminPassword(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	s.changePassword(w, r, u)
}

// Only the authenticated account's display name is editable. Login identifiers
// and privileges cannot be supplied through the profile endpoint.
func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Name string `json:"display_name"`
	}
	if !read(w, r, &b) {
		return
	}
	name := strings.TrimSpace(b.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		fail(w, 400, "显示名称需为 1–80 个字符，不能包含控制字符")
		return
	}
	err := s.DB.QueryRowContext(r.Context(), `WITH updated AS (
 UPDATE users SET display_name=$1 WHERE id=$2 AND is_active AND display_name<>$1 RETURNING id,display_name
 ), logged AS (INSERT INTO platform_events(actor_id,action,target_type,target_id)
 SELECT id,'account.profile','user',id FROM updated)
 SELECT display_name FROM updated UNION ALL
 SELECT display_name FROM users WHERE id=$2 AND is_active AND display_name=$1`, name, u.ID).Scan(&u.DisplayName)
	if err != nil {
		sessionError(w, err)
		return
	}
	reply(w, 200, u)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u user) {
	var b struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !read(w, r, &b) {
		return
	}
	if len(b.Current) > 72 || len(b.New) < 12 || len(b.New) > 72 || b.New == b.Current {
		fail(w, 400, "新密码需为 12–72 字节且与当前密码不同")
		return
	}
	if !s.allow(w, r, "change-password:"+strconv.FormatInt(u.ID, 10), time.Minute, 5) {
		return
	}
	var current string
	if err := s.DB.QueryRowContext(r.Context(), "SELECT password_hash FROM users WHERE id=$1 AND global_role=$2 AND is_active", u.ID, u.GlobalRole).Scan(&current); err != nil {
		fail(w, 503, "密码修改暂不可用")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(current), []byte(b.Current)) != nil {
		fail(w, 403, "当前密码不正确")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(b.New), 12)
	if err != nil {
		fail(w, 400, "新密码无效")
		return
	}
	var version int64
	err = s.DB.QueryRowContext(r.Context(), `WITH changed AS (UPDATE users SET password_hash=$2,password_version=password_version+1
 WHERE id=$1 AND password_hash=$3 AND is_active AND global_role=$4 AND password_version=$5
 AND NOT EXISTS (SELECT 1 FROM account_password_resets WHERE user_id=$1 AND ended_at IS NULL AND expires_at<=now())
 RETURNING id,password_version), logged AS (
 INSERT INTO platform_events(actor_id,action,target_type,target_id)
 SELECT id,'account.password','user',id FROM changed
 ), closed AS (
 UPDATE account_password_resets SET ended_at=now() FROM changed WHERE user_id=changed.id AND ended_at IS NULL)
 SELECT password_version FROM changed`, u.ID, string(hash), current, u.GlobalRole, u.Version).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "账号状态已变化，请重新登录")
		return
	}
	if err != nil {
		fail(w, 503, "密码修改暂不可用")
		return
	}
	http.SetCookie(w, sessionCookie("", -1))
	reply(w, 200, nil)
}
