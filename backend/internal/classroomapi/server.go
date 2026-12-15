package classroomapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"eduoj.local/backend/internal/monitor"
	"eduoj.local/backend/internal/storage"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

type Server struct {
	Monitor       *monitor.Monitor
	DB            *sql.DB
	Cache         *redis.Client
	SigningKey    []byte
	Files         storage.Courseware
	CaseDirectory string
	FileServeMode string
}

type user struct {
	Version     int64  `json:"-"`
	MustChange  bool   `json:"must_change_password,omitempty"`
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	GlobalRole  string `json:"global_role"`
}
type userHandler func(http.ResponseWriter, *http.Request, user)

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/register", s.register)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/refresh", s.refresh)
	mux.HandleFunc("GET /api/v1/admin/audit", s.withUser(s.auditEvents))
	mux.HandleFunc("GET /api/v1/admin/judge-queue", s.withUser(s.judgeQueue))
	mux.HandleFunc("GET /api/v1/admin/status", s.withUser(s.clusterStatus))
	mux.HandleFunc("GET /api/v1/admin/courses", s.withUser(s.adminCourses))
	mux.HandleFunc("GET /api/v1/admin/users", s.withUser(s.users))
	mux.HandleFunc("GET /api/v1/admin/users/{id}/password-resets", s.withUser(s.passwordResets))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/reset-password", s.withUser(s.resetUserPassword))
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", s.withUser(s.setUserActive))
	mux.HandleFunc("DELETE /api/v1/courses/{id}", s.withUser(s.removeCourse))
	mux.HandleFunc("POST /api/v1/admin/password", s.withUser(s.changeAdminPassword))
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("PATCH /api/v1/me", s.withUser(s.updateProfile))
	mux.HandleFunc("POST /api/v1/me/password", s.withUser(s.changePassword))
	mux.HandleFunc("GET /api/v1/me", s.withUser(func(w http.ResponseWriter, r *http.Request, u user) { reply(w, 200, u) }))
	mux.HandleFunc("GET /api/v1/courses", s.optionalUser(s.courses))
	mux.HandleFunc("POST /api/v1/courses", s.withUser(s.createCourse))
	mux.HandleFunc("PATCH /api/v1/courses/{id}", s.withUser(s.courseSettings))
	mux.HandleFunc("POST /api/v1/courses/join-by-code", s.withUser(s.joinByCode))
	mux.HandleFunc("GET /api/v1/courses/{id}/members", s.withUser(s.members))
	mux.HandleFunc("PUT /api/v1/courses/{id}/members", s.withUser(s.memberChange))
	mux.HandleFunc("DELETE /api/v1/courses/{id}/members/{member}", s.withUser(s.memberChange))
	mux.HandleFunc("POST /api/v1/courses/{id}/assets", s.withUser(s.upload))
	mux.HandleFunc("GET /api/v1/assets/{id}/content", s.optionalUser(s.assetContent))
	mux.HandleFunc("GET /api/v1/lessons/{lesson}/asset", s.optionalUser(s.assetContent))
	mux.HandleFunc("PATCH /api/v1/exercises/{id}/visibility", s.withUser(s.exerciseVisibility))
	mux.HandleFunc("POST /api/v1/exercises/{id}/grading/preview", s.withUser(s.grading))
	mux.HandleFunc("PATCH /api/v1/exercises/{id}/grading", s.withUser(s.grading))
	mux.HandleFunc("GET /api/v1/courses/{id}/my-submissions", s.withUser(s.mySubmissions))
	mux.HandleFunc("POST /api/v1/courses/{id}/chapters", s.withUser(s.chapter))
	mux.HandleFunc("PUT /api/v1/courses/{id}/chapters/{chapter}", s.withUser(s.chapter))
	mux.HandleFunc("POST /api/v1/courses/{id}/archive", s.withUser(s.archive))
	mux.HandleFunc("POST /api/v1/courses/{id}/restore", s.withUser(s.restore))
	mux.HandleFunc("PATCH /api/v1/courses/{id}/learning-access", s.withUser(s.learningAccess))
	mux.HandleFunc("POST /api/v1/courses/{id}/students", s.withUser(s.memberChange))

	mux.HandleFunc("GET /api/v1/courses/{id}/cover", s.optionalUser(s.courseCover))
	mux.HandleFunc("GET /api/v1/courses/{id}", s.optionalUser(s.course))
	mux.HandleFunc("POST /api/v1/courses/{id}/lessons", s.withUser(s.saveLesson))
	mux.HandleFunc("PUT /api/v1/courses/{id}/lessons/{lesson}", s.withUser(s.saveLesson))
	mux.HandleFunc("POST /api/v1/courses/{id}/join", s.withUser(s.join))
	mux.HandleFunc("POST /api/v1/courses/{id}/publish", s.withUser(s.publish))
	mux.HandleFunc("GET /api/v1/courses/{id}/gradebook", s.withUser(s.gradebook))
	mux.HandleFunc("GET /api/v1/courses/{id}/gradebook/matrix", s.withUser(s.gradeMatrix))
	mux.HandleFunc("GET /api/v1/courses/{id}/gradebook.csv", s.withUser(s.gradeCSV))
	mux.HandleFunc("GET /api/v1/checker/template", s.withUser(s.checkerDefault))
	mux.HandleFunc("POST /api/v1/checker/builds", s.withUser(s.compileChecker))
	mux.HandleFunc("GET /api/v1/checker/builds/{id}", s.withUser(s.checkerResult))
	mux.HandleFunc("GET /api/v1/bank", s.withUser(s.bankList))
	mux.HandleFunc("GET /api/v1/bank/{id}", s.withUser(s.bankDetail))
	mux.HandleFunc("POST /api/v1/bank/programs", s.withUser(s.saveProblem))
	mux.HandleFunc("PUT /api/v1/bank/{id}/program", s.withUser(s.saveProblem))
	mux.HandleFunc("POST /api/v1/bank/choices", s.withUser(s.saveBankChoice))
	mux.HandleFunc("PUT /api/v1/bank/{id}/choice", s.withUser(s.saveBankChoice))
	mux.HandleFunc("POST /api/v1/bank/{id}/grants", s.withUser(s.bankShare))
	mux.HandleFunc("POST /api/v1/bank/{id}/trials", s.withUser(s.bankTrial))
	mux.HandleFunc("GET /api/v1/bank/trials/{id}", s.withUser(s.readBankTrial))
	mux.HandleFunc("POST /api/v1/courses/{id}/bank-items", s.withUser(s.linkProblem))
	mux.HandleFunc("POST /api/v1/courses/{id}/exercises", s.withUser(s.saveChoice))
	mux.HandleFunc("PUT /api/v1/exercises/{id}", s.withUser(s.saveChoice))
	mux.HandleFunc("GET /api/v1/exercises/{id}/choice-attempts", s.withUser(s.choiceHistory))
	mux.HandleFunc("GET /api/v1/exercises/{id}/testcases", s.optionalUser(s.listCases))
	mux.HandleFunc("PUT /api/v1/exercises/{id}/templates", s.withUser(s.saveTemplates))
	mux.HandleFunc("POST /api/v1/exercises/{id}/testcases", s.withUser(s.importCases))
	mux.HandleFunc("PATCH /api/v1/testcases/{id}", s.withUser(s.editCase))
	mux.HandleFunc("GET /api/v1/testcases/{id}/preview", s.optionalUser(s.caseContent))
	mux.HandleFunc("GET /api/v1/testcases/{id}/download", s.optionalUser(s.caseContent))
	mux.HandleFunc("POST /api/v1/exercises/{id}/submissions", s.withUser(s.submit))
	mux.HandleFunc("GET /api/v1/submissions/{id}", s.withUser(s.submission))
	mux.HandleFunc("GET /api/v1/submissions/{id}/runs", s.withUser(s.runs))
	mux.HandleFunc("GET /api/v1/submissions/stream", s.withUser(s.stream))
	mux.HandleFunc("GET /api/v1/courses/{id}/submissions", s.withUser(s.submissions))
	mux.HandleFunc("POST /api/v1/submissions/{id}/rejudge", s.withUser(s.rejudgeOne))
	mux.HandleFunc("POST /api/v1/exercises/{id}/rejudge", s.withUser(s.rejudgeExercise))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !httpsRequest(r) {
			fail(w, 426, "请通过 HTTPS 访问教学服务")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && r.Method != "GET" {
			v, err := url.Parse(origin)
			if err != nil || v.Scheme != "https" || !strings.EqualFold(v.Host, r.Host) {
				fail(w, 403, "请求来源不匹配")
				return
			}
		}
		budget := 5 * time.Second
		if r.URL.Path == "/api/v1/submissions/stream" {
			budget = time.Minute
		}
		if r.Method == "POST" && (strings.HasSuffix(r.URL.Path, "/assets") || strings.HasSuffix(r.URL.Path, "/testcases")) {
			budget = 2 * time.Minute
		}
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}
func proxyLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip, e := netip.ParseAddr(host)
	return err == nil && e == nil && ip.IsLoopback()
}
func httpsRequest(r *http.Request) bool {
	return r.TLS != nil || (proxyLocal(r) && r.Header.Get("X-Forwarded-Proto") == "https")
}
func clientIP(r *http.Request) string {
	if proxyLocal(r) {
		if ip, err := netip.ParseAddr(r.Header.Get("X-Real-IP")); err == nil {
			return ip.String()
		}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}
func send(w http.ResponseWriter, status, code int, msg string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
}
func reply(w http.ResponseWriter, status int, data any)  { send(w, status, 0, "ok", data) }
func fail(w http.ResponseWriter, status int, msg string) { send(w, status, 1, msg, nil) }
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	return readJSON(w, r, v, false)
}
func readJSON(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	body, err := io.ReadAll(r.Body)
	if err != nil || !utf8.Valid(body) {
		fail(w, 400, "请求内容无效")
		return false
	}
	if allowEmpty && len(body) == 0 {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, 400, "请求内容无效")
		return false
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		fail(w, 400, "请求内容无效")
		return false
	}
	return true
}
func id(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }
func randomKey() (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

var rate = redis.NewScript(`
local t=redis.call('TIME')
local now=t[1]*1000+math.floor(t[2]/1000)
redis.call('ZREMRANGEBYSCORE',KEYS[1],'-inf',now-ARGV[1])
if redis.call('ZCARD',KEYS[1])>=tonumber(ARGV[2]) then return 0 end
redis.call('ZADD',KEYS[1],now,ARGV[3])
redis.call('PEXPIRE',KEYS[1],ARGV[1])
return 1`)

func (s *Server) allow(w http.ResponseWriter, r *http.Request, key string, window time.Duration, limit int) bool {
	nonce, err := randomKey()
	if err != nil {
		fail(w, 503, "服务暂不可用")
		return false
	}
	n, err := rate.Run(r.Context(), s.Cache, []string{"eduoj:rate:" + key}, window.Milliseconds(), limit, nonce).Int()
	if err != nil {
		fail(w, 503, "限流服务暂不可用")
		return false
	}
	if n == 0 {
		fail(w, 429, "请求过于频繁，请稍后再试")
		return false
	}
	return true
}
